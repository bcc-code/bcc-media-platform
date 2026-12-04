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
	mpv     *mediapackagevod.Client
	queries *sqlc.Queries
}

func (s services) GetS3Client() *s3.Client                     { return s.s3 }
func (s services) GetMediaPackageVOD() *mediapackagevod.Client { return s.mpv }
func (s services) GetQueries() *sqlc.Queries                   { return s.queries }

type config struct{ bucket string }

func (c config) GetStorageBucket() *string { return aws.String(c.bucket) }

func main() {
	del := flag.Bool("delete", false, "actually delete; without it this is a dry run")
	limit := flag.Int("limit", 200, "max assets to process")
	flag.Parse()

	log.ConfigureGlobalLogger(zerolog.InfoLevel)
	ctx := context.Background()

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

	dryRun := !*del
	err = asset.CleanupUnused(ctx,
		services{s3: s3.NewFromConfig(awsCfg), mpv: mediapackagevod.NewFromConfig(awsCfg), queries: sqlc.New(db)},
		config{bucket: bucket},
		events.AssetsCleanup{DryRun: &dryRun, Limit: *limit},
	)
	if err != nil {
		log.L.Fatal().Err(err).Send()
	}
}
