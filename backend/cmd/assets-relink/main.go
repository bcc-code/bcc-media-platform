// Command assets-relink runs the assets.relink job (docs/b2-delivery.md) from
// a developer machine. It only needs DB_CONNECTION_STRING, for a user that may
// update episodes, episodes_assets, mediaitems, mediaitems_assets and timedmetadata.
package main

import (
	"context"
	"database/sql"
	"flag"
	"os"
	"strconv"
	"strings"

	"github.com/bcc-code/bcc-media-platform/backend/asset"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/rs/zerolog"
)

type services struct{ db *sql.DB }

func (s services) GetDatabase() *sql.DB      { return s.db }
func (s services) GetQueries() *sqlc.Queries { return sqlc.New(s.db) }

func main() {
	relink := flag.Bool("relink", false, "actually relink; without it this is a dry run")
	revert := flag.Bool("revert", false, "link back to the MediaPackage assets")
	limit := flag.Int("limit", 0, "max assets to relink; 0 is the job's default")
	ids := flag.String("ids", "", "only these assets (old or new ids, comma separated)")
	minDuration := flag.Int("min-duration", 0, "only assets of at least this many seconds")
	maxDuration := flag.Int("max-duration", 0, "only assets of at most this many seconds (59 selects shorts)")
	flag.Parse()

	log.ConfigureGlobalLogger(zerolog.InfoLevel)
	ctx := context.Background()

	if flag.NArg() > 0 {
		log.L.Fatal().Strs("args", flag.Args()).Msg("unexpected arguments")
	}
	assetIDs, err := parseIDs(*ids)
	if err != nil {
		log.L.Fatal().Err(err).Msg("bad -ids")
	}

	db, dbErr := utils.MustCreateDBClient(ctx, utils.DatabaseConfig{ConnectionString: os.Getenv("DB_CONNECTION_STRING")})
	if err := <-dbErr; err != nil {
		log.L.Fatal().Err(err).Msg("connecting to database")
	}

	dryRun := !*relink
	err = asset.Relink(ctx, services{db}, events.AssetsRelink{
		DryRun:      &dryRun,
		Limit:       *limit,
		AssetIDs:    assetIDs,
		MinDuration: *minDuration,
		MaxDuration: *maxDuration,
		Revert:      *revert,
	})
	if err != nil {
		log.L.Fatal().Err(err).Send()
	}
}

func parseIDs(s string) ([]int32, error) {
	var out []int32
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		id, err := strconv.ParseInt(f, 10, 32)
		if err != nil {
			return nil, err
		}
		out = append(out, int32(id))
	}
	return out, nil
}
