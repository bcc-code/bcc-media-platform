package main

import (
	"context"
	"flag"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/mediapackagevod"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bcc-code/bcc-media-platform/backend/asset"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/rs/zerolog"
)

type services struct {
	s3      *s3.Client
	b2      *s3.Client
	mpv     *mediapackagevod.Client
	queries *sqlc.Queries
}

func (s services) GetS3Client() *s3.Client                     { return s.s3 }
func (s services) GetB2Client() *s3.Client                     { return s.b2 }
func (s services) GetMediaPackageVOD() *mediapackagevod.Client { return s.mpv }
func (s services) GetQueries() *sqlc.Queries                   { return s.queries }

type config struct{ bucket, b2Bucket string }

func (c config) GetStorageBucket() *string { return aws.String(c.bucket) }
func (c config) GetB2Bucket() *string      { return aws.String(c.b2Bucket) }

func main() {
	del := flag.Bool("delete", false, "actually delete; without it this is a dry run")
	limit := flag.Int("limit", 0, "max assets (or files with -episode-files) to process; 0 is the job's default")
	episodeFiles := flag.Bool("episode-files", false, "clean up download files of old and unpublished episodes instead of unused assets")
	minAgeDays := flag.Int("min-age-days", 30, "only unused assets created at least this many days ago (not with -episode-files)")
	flag.Parse()

	log.ConfigureGlobalLogger(zerolog.InfoLevel)
	ctx := context.Background()

	if *minAgeDays < 1 {
		log.L.Fatal().Msg("-min-age-days must be at least 1")
	}

	bucket := os.Getenv("AWS_STORAGE_BUCKET")
	if bucket == "" {
		log.L.Fatal().Msg("AWS_STORAGE_BUCKET is required")
	}

	db, dbErr := utils.MustCreateDBClient(ctx, utils.DatabaseConfig{ConnectionString: os.Getenv("DB_CONNECTION_STRING")})
	if err := <-dbErr; err != nil {
		log.L.Fatal().Err(err).Msg("connecting to database")
	}

	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithDefaultRegion("eu-north-1"))
	if err != nil {
		log.L.Fatal().Err(err).Msg("loading AWS config")
	}

	b2 := asset.B2Config{
		Endpoint: os.Getenv("B2_ENDPOINT"),
		Region:   os.Getenv("B2_REGION"),
		KeyID:    os.Getenv("B2_KEY_ID"),
		AppKey:   os.Getenv("B2_APP_KEY"),
		Bucket:   os.Getenv("B2_BUCKET"),
	}
	if !b2.Configured() {
		log.L.Warn().Msg("B2_* not set; B2 assets are skipped")
	}

	dryRun := !*del
	svc := services{s3: s3.NewFromConfig(awsCfg), b2: asset.NewB2Client(b2), mpv: mediapackagevod.NewFromConfig(awsCfg), queries: sqlc.New(db)}
	cfg := config{bucket: bucket, b2Bucket: b2.Bucket}
	if *episodeFiles {
		err = asset.CleanupEpisodeFiles(ctx, svc, cfg, events.EpisodeFilesCleanup{DryRun: &dryRun, Limit: *limit})
	} else {
		err = asset.CleanupUnused(ctx, svc, cfg, events.AssetsCleanup{DryRun: &dryRun, Limit: *limit, MinAgeDays: *minAgeDays})
	}
	if err != nil {
		log.L.Fatal().Err(err).Send()
	}
}
