package asset

import (
	"context"
	"strings"
	"time"

	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/dustin/go-humanize"
	"github.com/samber/lo"
	"go.opentelemetry.io/otel"
	"gopkg.in/guregu/null.v4"
)

const (
	episodeFilesMaxAgeMonths = 2
	episodeFilesDefaultLimit = 5000
	episodeFilesBatchSize    = 1000
)

// Published episodes downloadable for these groups keep their files.
var publicKidsGroups = []string{"kids-web-public", "kids-public", "kids-mobile-public", "bible-kids-public"}

// CleanupEpisodeFiles deletes the download files (not the streams) of episodes
// that are unpublished or were published more than two months ago.
func CleanupEpisodeFiles(ctx context.Context, s cleanupServices, c cleanupConfig, msg events.EpisodeFilesCleanup) error {
	ctx, span := otel.Tracer("asset").Start(ctx, "CleanupEpisodeFiles")
	defer span.End()

	dryRun := msg.DryRun == nil || *msg.DryRun
	q := s.GetQueries()

	groups, err := q.ListUsergroups(ctx)
	if err != nil {
		return merry.Wrap(err)
	}
	if !lo.SomeBy(groups, func(g sqlc.ListUsergroupsRow) bool { return lo.Contains(publicKidsGroups, g.Code) }) {
		return merry.Errorf("none of the usergroups %v exist; refusing to delete files kids may need", publicKidsGroups)
	}

	storages := []string{common.StorageS3Assets}
	if s.GetB2Client() != nil {
		storages = append(storages, common.StorageB2)
	}

	params := sqlc.ListExpiredEpisodeFilesParams{
		KeepGroups: publicKidsGroups,
		Cutoff:     time.Now().AddDate(0, -episodeFilesMaxAgeMonths, 0),
		Storages:   storages,
	}
	// A dry run only reads the database, so it reports everything.
	if msg.Limit > 0 {
		params.MaxCount = null.IntFrom(int64(msg.Limit))
	} else if !dryRun {
		params.MaxCount = null.IntFrom(episodeFilesDefaultLimit)
	}
	files, err := q.ListExpiredEpisodeFiles(ctx, params)
	if err != nil {
		return merry.Wrap(err)
	}

	for assetID, fs := range lo.GroupBy(files, func(f sqlc.ListExpiredEpisodeFilesRow) int32 { return f.AssetID }) {
		log.L.Info().Bool("dryRun", dryRun).Int32("assetID", assetID).Int("files", len(fs)).
			Str("size", humanize.IBytes(uint64(filesSize(fs)))).Str("firstPath", fs[0].Path).
			Msg("expired episode files")
	}

	var deleted, failed int
	if !dryRun {
		for storage, fs := range lo.GroupBy(files, func(f sqlc.ListExpiredEpisodeFilesRow) string { return f.Storage }) {
			client, bucket := s.GetS3Client(), c.GetStorageBucket()
			if storage == common.StorageB2 {
				client, bucket = s.GetB2Client(), c.GetB2Bucket()
			}
			for _, batch := range lo.Chunk(fs, episodeFilesBatchSize) {
				// Objects first: a failed batch keeps its rows and is retried next run.
				keys := lo.Uniq(lo.Map(batch, func(f sqlc.ListExpiredEpisodeFilesRow, _ int) string { return strings.TrimLeft(f.Path, "/") }))
				if err := deleteKeys(ctx, client, bucket, keys); err != nil {
					log.L.Error().Err(err).Str("storage", storage).Msg("deleting episode files")
					failed += len(batch)
					continue
				}
				ids := lo.Map(batch, func(f sqlc.ListExpiredEpisodeFilesRow, _ int) int32 { return f.ID })
				if err := q.DeleteAssetFiles(ctx, ids); err != nil {
					log.L.Error().Err(err).Str("storage", storage).Msg("deleting episode file rows")
					failed += len(batch)
					continue
				}
				deleted += len(batch)
			}
		}
	}

	log.L.Info().
		Bool("dryRun", dryRun).
		Int("candidates", len(files)).
		Int("deleted", deleted).
		Int("failed", failed).
		Str("size", humanize.IBytes(uint64(filesSize(files)))).
		Msg("episode files cleanup finished")
	return nil
}

// filesSize skips the -1 the ingest stores for unknown sizes.
func filesSize(files []sqlc.ListExpiredEpisodeFilesRow) int64 {
	return lo.SumBy(files, func(f sqlc.ListExpiredEpisodeFilesRow) int64 { return max(f.Size, 0) })
}
