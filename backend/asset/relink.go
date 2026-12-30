package asset

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"go.opentelemetry.io/otel"
	"gopkg.in/guregu/null.v4"
)

const (
	encodingVersionBTV = "btv"
	relinkDefaultLimit = 200
	// The B2 package rounds the duration to whole seconds.
	relinkMaxDurationDiff = 1
)

type relinkServices interface {
	GetDatabase() *sql.DB
	GetQueries() *sqlc.Queries
}

// Relink points episodes and media items from their MediaPackage asset to the
// B2 asset re-packer made from it (same main_storage_path), with the chapters.
// Revert does the opposite. The old asset is kept, but is unused from then on,
// so CleanupUnused may delete it: reverting is only possible until then.
func Relink(ctx context.Context, s relinkServices, msg events.AssetsRelink) error {
	ctx, span := otel.Tracer("asset").Start(ctx, "Relink")
	defer span.End()

	dryRun := msg.DryRun == nil || *msg.DryRun
	limit := msg.Limit
	if limit <= 0 && !dryRun {
		limit = relinkDefaultLimit
	}

	params := sqlc.ListAssetRelinksParams{
		FromEncoding: encodingVersionBTV,
		ToEncoding:   common.EncodingVersionB2V1,
		AssetIds:     msg.AssetIDs,
		MinDuration:  null.NewInt(int64(msg.MinDuration), msg.MinDuration > 0),
		MaxDuration:  null.NewInt(int64(msg.MaxDuration), msg.MaxDuration > 0),
	}
	if params.AssetIds == nil {
		params.AssetIds = []int32{}
	}
	if msg.Revert {
		params.FromEncoding, params.ToEncoding = params.ToEncoding, params.FromEncoding
	}
	pairs, err := s.GetQueries().ListAssetRelinks(ctx, params)
	if err != nil {
		return merry.Wrap(err)
	}

	var relinked, skipped, failed int
	for _, p := range pairs {
		if limit > 0 && relinked+failed >= limit {
			break
		}
		l := log.L.With().Int32("from", p.FromID).Int32("to", p.ToID).Str("path", p.StoragePath).Str("name", p.Name).Logger()
		if problems := relinkProblems(p, msg.Revert); len(problems) > 0 {
			l.Warn().Strs("problems", problems).Msg("not relinking asset")
			skipped++
			continue
		}
		if dryRun {
			l.Info().Msg("dry run: would relink asset")
			relinked++
			continue
		}
		n, err := relinkAsset(ctx, s.GetDatabase(), s.GetQueries(), p)
		if err != nil {
			l.Error().Err(err).Msg("relinking asset")
			failed++
			continue
		}
		l.Info().Int64("episodes", n.episodes).Int64("mediaItems", n.mediaItems).Int64("chapters", n.chapters).Msg("relinked asset")
		relinked++
	}

	log.L.Info().
		Bool("dryRun", dryRun).
		Bool("revert", msg.Revert).
		Int("candidates", len(pairs)).
		Int("relinked", relinked).
		Int("skipped", skipped).
		Int("failed", failed).
		Msg("asset relink finished")
	return nil
}

// relinkProblems says why the target must not replace the asset: viewers
// would lose something, or it is unclear which asset to use.
func relinkProblems(p sqlc.ListAssetRelinksRow, revert bool) []string {
	var out []string
	if p.Targets != 1 {
		out = append(out, fmt.Sprintf("%d possible targets", p.Targets))
	}
	if p.ToStreams == 0 {
		out = append(out, "target has no streams")
	}
	if revert {
		return out
	}
	if diff := p.FromDuration - p.ToDuration; diff > relinkMaxDurationDiff || diff < -relinkMaxDurationDiff {
		out = append(out, fmt.Sprintf("duration %ds, target %ds", p.FromDuration, p.ToDuration))
	}
	if len(p.MissingAudio) > 0 {
		out = append(out, "target lacks audio: "+strings.Join(p.MissingAudio, ", "))
	}
	if len(p.MissingSubtitles) > 0 {
		out = append(out, "target lacks subtitles: "+strings.Join(p.MissingSubtitles, ", "))
	}
	if p.ToFiles < p.FromFiles {
		out = append(out, fmt.Sprintf("%d download files, target %d", p.FromFiles, p.ToFiles))
	}
	return out
}

type relinkCounts struct{ episodes, mediaItems, chapters int64 }

func relinkAsset(ctx context.Context, db *sql.DB, queries *sqlc.Queries, p sqlc.ListAssetRelinksRow) (n relinkCounts, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return n, merry.Wrap(err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	q := queries.WithTx(tx)

	// Not while the same folder is being delivered again (syncB2Asset).
	if err = q.LockAssetStoragePath(ctx, p.StoragePath); err != nil {
		return n, merry.Wrap(err)
	}
	var rows int64
	if n.episodes, err = q.RelinkEpisodes(ctx, sqlc.RelinkEpisodesParams{ToID: p.ToID, FromID: p.FromID}); err != nil {
		return n, merry.Wrap(err)
	}
	if rows, err = q.RelinkEpisodesAssets(ctx, sqlc.RelinkEpisodesAssetsParams{ToID: p.ToID, FromID: p.FromID}); err != nil {
		return n, merry.Wrap(err)
	}
	n.episodes += rows
	if n.mediaItems, err = q.RelinkMediaItems(ctx, sqlc.RelinkMediaItemsParams{ToID: p.ToID, FromID: p.FromID}); err != nil {
		return n, merry.Wrap(err)
	}
	if rows, err = q.RelinkMediaItemsAssets(ctx, sqlc.RelinkMediaItemsAssetsParams{ToID: p.ToID, FromID: p.FromID}); err != nil {
		return n, merry.Wrap(err)
	}
	n.mediaItems += rows
	if n.chapters, err = q.MoveAssetTimedMetadata(ctx, sqlc.MoveAssetTimedMetadataParams{ToID: p.ToID, FromID: p.FromID}); err != nil {
		return n, merry.Wrap(err)
	}
	err = merry.Wrap(tx.Commit())
	return n, err
}
