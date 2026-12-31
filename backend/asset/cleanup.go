package asset

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ansel1/merry/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/mediapackagevod"
	mpvtypes "github.com/aws/aws-sdk-go-v2/service/mediapackagevod/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/dustin/go-humanize"
	"go.opentelemetry.io/otel"
)

const (
	cleanupMinAge       = 30 * 24 * time.Hour
	cleanupDefaultLimit = 200
)

type cleanupServices interface {
	GetS3Client() *s3.Client
	GetB2Client() *s3.Client
	GetMediaPackageVOD() *mediapackagevod.Client
	GetQueries() *sqlc.Queries
}

type cleanupConfig interface {
	GetStorageBucket() *string
	GetB2Bucket() *string
}

// CleanupUnused deletes assets no episode or media item references, with their
// files (S3, or B2 for B2 encodings) and MediaPackage asset.
func CleanupUnused(ctx context.Context, s cleanupServices, c cleanupConfig, msg events.AssetsCleanup) error {
	ctx, span := otel.Tracer("asset").Start(ctx, "CleanupUnused")
	defer span.End()

	dryRun := msg.DryRun == nil || *msg.DryRun
	limit := msg.Limit
	if limit <= 0 {
		limit = cleanupDefaultLimit
	}
	minAge := cleanupMinAge
	if msg.MinAgeDays > 0 {
		minAge = time.Duration(msg.MinAgeDays) * 24 * time.Hour
	}

	assets, err := s.GetQueries().ListUnusedAssets(ctx, sqlc.ListUnusedAssetsParams{
		CreatedBefore: time.Now().Add(-minAge),
		MaxCount:      int32(limit),
	})
	if err != nil {
		return merry.Wrap(err)
	}

	var deleted, failed, objectsTotal int
	var bytesTotal int64
	for _, a := range assets {
		l := log.L.With().Int32("assetID", a.ID).Str("path", a.MainStoragePath.String).Str("arn", a.AwsArn.String).Str("encoding", a.EncodingVersion.String).Logger()

		client, bucket := s.GetS3Client(), c.GetStorageBucket()
		if _, onB2 := common.Encodings[a.EncodingVersion.String]; onB2 {
			client, bucket = s.GetB2Client(), c.GetB2Bucket()
			if client == nil {
				// Keep the row, or its B2 files would be orphaned.
				l.Error().Msg("B2 not configured; skipping B2 asset")
				failed++
				continue
			}
		}

		var keys []string
		var size int64
		prefix := strings.TrimRight(strings.TrimSpace(a.MainStoragePath.String), "/")
		if prefix != "" {
			keys, size, err = listKeys(ctx, client, bucket, prefix+"/")
			if err != nil {
				l.Error().Err(err).Msg("listing objects")
				failed++
				continue
			}
		}
		objectsTotal += len(keys)
		bytesTotal += size

		if dryRun {
			l.Info().Int("objects", len(keys)).Str("size", humanize.IBytes(uint64(size))).Msg("dry run: would delete unused asset")
			continue
		}

		if err := deleteKeys(ctx, client, bucket, keys); err != nil {
			l.Error().Err(err).Msg("deleting objects")
			failed++
			continue
		}
		if a.AwsArn.Valid && a.AwsArn.String != "" {
			if err := deleteMediaPackageAsset(ctx, s.GetMediaPackageVOD(), a.AwsArn.String); err != nil {
				l.Error().Err(err).Msg("deleting MediaPackage asset")
				failed++
				continue
			}
		}
		if err := s.GetQueries().DeleteAssetByID(ctx, a.ID); err != nil {
			l.Error().Err(err).Msg("deleting asset row")
			failed++
			continue
		}
		l.Info().Int("objects", len(keys)).Str("size", humanize.IBytes(uint64(size))).Msg("deleted unused asset")
		deleted++
	}

	log.L.Info().
		Bool("dryRun", dryRun).
		Int("candidates", len(assets)).
		Int("deleted", deleted).
		Int("failed", failed).
		Int("objects", objectsTotal).
		Int64("bytes", bytesTotal).
		Str("size", humanize.IBytes(uint64(bytesTotal))).
		Msg("unused asset cleanup finished")
	return nil
}

func listKeys(ctx context.Context, client *s3.Client, bucket *string, prefix string) ([]string, int64, error) {
	var keys []string
	var size int64
	p := s3.NewListObjectsV2Paginator(client, &s3.ListObjectsV2Input{Bucket: bucket, Prefix: aws.String(prefix)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, 0, merry.Wrap(err)
		}
		for _, o := range page.Contents {
			keys = append(keys, *o.Key)
			size += o.Size
		}
	}
	return keys, size, nil
}

func deleteKeys(ctx context.Context, client *s3.Client, bucket *string, keys []string) error {
	for start := 0; start < len(keys); start += 1000 {
		end := min(start+1000, len(keys))
		ids := make([]s3types.ObjectIdentifier, 0, end-start)
		for _, k := range keys[start:end] {
			ids = append(ids, s3types.ObjectIdentifier{Key: aws.String(k)})
		}
		out, err := client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: bucket,
			Delete: &s3types.Delete{Objects: ids, Quiet: true},
		})
		if err != nil {
			return merry.Wrap(err)
		}
		if len(out.Errors) > 0 {
			return merry.Errorf("%d objects failed to delete, first: %s: %s", len(out.Errors), aws.ToString(out.Errors[0].Key), aws.ToString(out.Errors[0].Message))
		}
	}
	return nil
}

func deleteMediaPackageAsset(ctx context.Context, client *mediapackagevod.Client, arn string) error {
	id := arn[strings.LastIndex(arn, "/")+1:]
	_, err := client.DeleteAsset(ctx, &mediapackagevod.DeleteAssetInput{Id: aws.String(id)})
	var nf *mpvtypes.NotFoundException
	if errors.As(err, &nf) {
		return nil
	}
	return merry.Wrap(err)
}
