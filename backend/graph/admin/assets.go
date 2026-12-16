package graph

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"

	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/graph/admin/model"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/samber/lo"
	null "gopkg.in/guregu/null.v4"
)

const (
	defaultAssetPageSize = 100
	maxAssetPageSize     = 500
)

// assetRow is the column set every admin asset query returns.
type assetRow = sqlc.AdminGetAssetsRow

func parseAssetID(id string) (int32, error) {
	n, err := strconv.ParseInt(id, 10, 32)
	if err != nil || n <= 0 {
		return 0, merry.New("invalid asset id", merry.WithUserMessage("invalid asset id"))
	}
	return int32(n), nil
}

func (r *Resolver) getAsset(ctx context.Context, id string) (*model.Asset, error) {
	assetID, err := parseAssetID(id)
	if err != nil {
		return nil, err
	}
	rows, err := r.Queries.AdminGetAssets(ctx, []int32{assetID})
	if err != nil {
		return nil, err
	}
	assets, err := r.assetsFromRows(ctx, rows)
	if err != nil || len(assets) == 0 {
		return nil, err
	}
	return assets[0], nil
}

func (r *Resolver) getAssetByStoragePath(ctx context.Context, path string, encodingVersion *string) (*model.Asset, error) {
	row, err := r.Queries.AdminGetAssetByStoragePath(ctx, sqlc.AdminGetAssetByStoragePathParams{
		Path:            path,
		EncodingVersion: null.StringFromPtr(encodingVersion),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	assets, err := r.assetsFromRows(ctx, []assetRow{assetRow(row)})
	if err != nil || len(assets) == 0 {
		return nil, err
	}
	return assets[0], nil
}

func (r *Resolver) listAssets(ctx context.Context, filter *model.AssetFilter, first *int, after *string) (*model.AssetConnection, error) {
	limit := defaultAssetPageSize
	if first != nil {
		if *first < 1 || *first > maxAssetPageSize {
			return nil, merry.New("first must be between 1 and 500", merry.WithUserMessage("first must be between 1 and 500"))
		}
		limit = *first
	}
	var afterID int32
	if after != nil && *after != "" {
		id, err := decodeAssetCursor(*after)
		if err != nil {
			return nil, err
		}
		afterID = id
	}
	if filter == nil {
		filter = &model.AssetFilter{}
	}

	// One extra row tells whether there is a next page.
	rows, err := r.Queries.AdminListAssets(ctx, sqlc.AdminListAssetsParams{
		AfterID:          afterID,
		EncodingVersions: lo.Ternary(filter.EncodingVersions == nil, []string{}, filter.EncodingVersions),
		MinDuration:      intPtrToNull(filter.MinDuration),
		MaxDuration:      intPtrToNull(filter.MaxDuration),
		Linked:           sql.NullBool{Bool: lo.FromPtr(filter.Linked), Valid: filter.Linked != nil},
		LimitCount:       int32(limit + 1),
	})
	if err != nil {
		return nil, err
	}
	hasNext := len(rows) > limit
	if hasNext {
		rows = rows[:limit]
	}
	var endCursor *string
	if len(rows) > 0 {
		endCursor = lo.ToPtr(encodeAssetCursor(rows[len(rows)-1].ID))
	}
	assets, err := r.assetsFromRows(ctx, lo.Map(rows, func(row sqlc.AdminListAssetsRow, _ int) assetRow { return assetRow(row) }))
	if err != nil {
		return nil, err
	}
	return &model.AssetConnection{
		Nodes:    assets,
		PageInfo: &model.PageInfo{HasNextPage: hasNext, EndCursor: endCursor},
	}, nil
}

const assetCursorPrefix = "asset:"

func encodeAssetCursor(id int32) string {
	return base64.RawURLEncoding.EncodeToString([]byte(assetCursorPrefix + strconv.Itoa(int(id))))
}

func decodeAssetCursor(cursor string) (int32, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || !strings.HasPrefix(string(raw), assetCursorPrefix) {
		return 0, merry.New("invalid cursor", merry.WithUserMessage("invalid cursor"))
	}
	return parseAssetID(strings.TrimPrefix(string(raw), assetCursorPrefix))
}

func intPtrToNull(v *int) null.Int {
	if v == nil {
		return null.Int{}
	}
	return null.IntFrom(int64(*v))
}

// assetsFromRows loads files, languages and links for all rows with one query each.
func (r *Resolver) assetsFromRows(ctx context.Context, rows []assetRow) ([]*model.Asset, error) {
	if len(rows) == 0 {
		return []*model.Asset{}, nil
	}
	ids := lo.Map(rows, func(row assetRow, _ int) int32 { return row.ID })

	files, err := r.Queries.AdminGetAssetFiles(ctx, ids)
	if err != nil {
		return nil, err
	}
	audio, err := r.Queries.AdminGetAssetAudioLanguages(ctx, ids)
	if err != nil {
		return nil, err
	}
	subs, err := r.Queries.AdminGetAssetSubtitleLanguages(ctx, ids)
	if err != nil {
		return nil, err
	}
	linked, err := r.Queries.AdminGetLinkedAssetIDs(ctx, ids)
	if err != nil {
		return nil, err
	}

	filesByAsset := lo.GroupBy(files, func(f sqlc.AdminGetAssetFilesRow) int32 { return f.AssetID })
	audioByAsset := lo.GroupBy(audio, func(l sqlc.AdminGetAssetAudioLanguagesRow) int32 { return l.AssetID })
	subsByAsset := lo.GroupBy(subs, func(l sqlc.AdminGetAssetSubtitleLanguagesRow) int32 { return l.AssetID })
	isLinked := lo.SliceToMap(linked, func(id int32) (int32, bool) { return id, true })

	return lo.Map(rows, func(row assetRow, _ int) *model.Asset {
		return &model.Asset{
			ID:               strconv.Itoa(int(row.ID)),
			Name:             row.Name,
			MediabankenID:    row.MediabankenID.Ptr(),
			Duration:         int(row.Duration),
			Source:           row.Source.Ptr(),
			PrimaryMediaType: row.PrimaryMediaType.Ptr(),
			MainStoragePath:  row.MainStoragePath.Ptr(),
			EncodingVersion:  row.EncodingVersion.Ptr(),
			Status:           row.Status.String,
			Linked:           isLinked[row.ID],
			Files: lo.Map(filesByAsset[row.ID], func(f sqlc.AdminGetAssetFilesRow, _ int) *model.AssetFile {
				return &model.AssetFile{
					Path:             f.Path,
					Storage:          f.Storage,
					MimeType:         f.MimeType,
					Type:             f.Type,
					AudioLanguage:    f.AudioLanguageID.Ptr(),
					SubtitleLanguage: f.SubtitleLanguageID.Ptr(),
					Resolution:       f.Resolution.Ptr(),
					Size:             float64(f.Size),
				}
			}),
			AudioLanguages:    lo.Map(audioByAsset[row.ID], func(l sqlc.AdminGetAssetAudioLanguagesRow, _ int) string { return l.Code }),
			SubtitleLanguages: lo.Map(subsByAsset[row.ID], func(l sqlc.AdminGetAssetSubtitleLanguagesRow, _ int) string { return l.Code }),
		}
	}), nil
}
