package asset

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/ansel1/merry/v2"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	"go.opentelemetry.io/otel"
	"gopkg.in/guregu/null.v4"
)

// ErrB2PackageInvalid marks a package that will not import as delivered
// (invalid JSON, missing files, unknown language). Retrying does not help;
// other errors are transient.
var ErrB2PackageInvalid = merry.Sentinel("b2 package invalid")

// b2KeyRegex limits stream keys to characters the stream-proxy passes to the
// CDN unescaped.
var b2KeyRegex = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)

func invalidB2(format string, args ...any) error {
	return merry.Wrap(ErrB2PackageInvalid, merry.WithMessagef(format, args...))
}

// B2IngestJSON is the package JSON delivered next to already packaged material
// on B2. It follows IngestJSONMeta, with streams instead of a SMIL file. Paths
// are relative to the JSON's folder.
type B2IngestJSON struct {
	ID               string           `json:"id"`
	Title            string           `json:"title"`
	Duration         string           `json:"duration"`
	Source           string           `json:"source"`
	PrimaryMediaType string           `json:"primary_media_type"`
	ChaptersFile     string           `json:"chapters_file"`
	Streams          []B2StreamMeta   `json:"streams"`
	Files            []IngestFileMeta `json:"files"`
	// Subtitles maps language to file. Only validated for now; a separate
	// subtitle import will store them.
	Subtitles map[string]string `json:"subtitles"`
}

// B2StreamMeta is one packaged stream in a B2IngestJSON.
type B2StreamMeta struct {
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	Configuration     string   `json:"configuration"`
	AudioLanguages    []string `json:"audiolanguages"`
	SubtitleLanguages []string `json:"subtitlelanguages"`
}

type b2Services interface {
	externalServices
	GetB2Client() *s3.Client
}

type b2Config interface {
	config
	GetB2Bucket() *string
}

// b2Store reads the delivered package from the B2 bucket.
type b2Store interface {
	read(ctx context.Context, key string) ([]byte, error)
	// size returns the object's size, or ok=false when it does not exist.
	size(ctx context.Context, key string) (size int64, ok bool, err error)
}

type s3B2Store struct {
	client *s3.Client
	bucket *string
}

func (s s3B2Store) read(ctx context.Context, key string) ([]byte, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: s.bucket, Key: aws.String(key)})
	if err != nil {
		var nsk *s3types.NoSuchKey
		if errors.As(err, &nsk) {
			return nil, invalidB2("b2 ingest: not found in B2: %s", key)
		}
		return nil, merry.Wrap(err, merry.WithMessagef("read b2://%s/%s", aws.ToString(s.bucket), key))
	}
	defer utils.LogError(out.Body.Close)
	b, err := io.ReadAll(out.Body)
	return b, merry.Wrap(err)
}

func readB2JSON(ctx context.Context, store b2Store, key string, obj any) error {
	b, err := store.read(ctx, key)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, obj); err != nil {
		return invalidB2("b2 ingest: parse %s: %v", key, err)
	}
	return nil
}

func (s s3B2Store) size(ctx context.Context, key string) (int64, bool, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: s.bucket, Key: aws.String(key)})
	if err != nil {
		var nf *s3types.NotFound
		if errors.As(err, &nf) {
			return 0, false, nil
		}
		return 0, false, merry.Wrap(err)
	}
	return out.ContentLength, true, nil
}

// b2Asset is the asset a package describes, with keys and sizes resolved.
type b2Asset struct {
	StoragePath      string
	Name             string
	Duration         int32
	MediabankenID    null.String
	Source           null.String
	PrimaryMediaType null.String
	Streams          []b2Stream
	Files            []b2File
	ChaptersKey      string
	// Chapters replace this asset's chapters when the package has a chapters_file.
	Chapters []TimedMetadata
}

type b2Stream struct {
	Path              string
	Type              string
	ConfigurationID   null.String
	AudioLanguages    []string
	SubtitleLanguages []string
}

type b2File struct {
	Path             string
	MimeType         string
	AudioLanguage    null.String
	SubtitleLanguage null.String
	Resolution       null.String
	Size             int64
}

// IngestB2 imports a package that is already packaged on B2: nothing is
// copied. A package delivered again updates its asset.
func IngestB2(ctx context.Context, services b2Services, config b2Config, event cloudevents.Event) error {
	ctx, span := otel.Tracer("asset").Start(ctx, "ingest-b2")
	defer span.End()

	msg := events.AssetDelivered{}
	if err := event.DataAs(&msg); err != nil {
		return merry.Wrap(err)
	}

	store := s3B2Store{client: services.GetB2Client(), bucket: config.GetB2Bucket()}
	if store.client == nil {
		return merry.New("b2 ingest is not configured")
	}

	want, err := loadB2Package(ctx, store, msg.JSONMetaPath)
	if err != nil {
		return err
	}

	changed, assetID, err := syncB2Asset(ctx, services.GetDatabase(), services.GetQueries(), want)
	if err != nil {
		return err
	}
	l := log.L.Info().Int32("assetID", assetID).Str("json", msg.JSONMetaPath).Int("chapters", len(want.Chapters))
	if !changed {
		l.Msg("b2 ingest: no changes")
	} else {
		l.Msg("b2 ingest: imported")
	}
	return nil
}

// loadB2Package reads and validates the package JSON and checks that every
// file it names exists in B2.
func loadB2Package(ctx context.Context, store b2Store, jsonKey string) (b2Asset, error) {
	jsonKey = strings.TrimPrefix(jsonKey, "/")
	base := path.Dir(jsonKey)
	if jsonKey == "" || base == "." {
		return b2Asset{}, invalidB2("b2 ingest: json must be in a folder: %q", jsonKey)
	}

	var meta B2IngestJSON
	if err := readB2JSON(ctx, store, jsonKey, &meta); err != nil {
		return b2Asset{}, err
	}

	want, err := b2AssetFromJSON(base, meta)
	if err != nil {
		return b2Asset{}, err
	}

	var missing []string
	check := func(key string) int64 {
		size, ok, err2 := store.size(ctx, key)
		if err2 != nil && err == nil {
			err = err2
		}
		if err2 == nil && !ok {
			missing = append(missing, key)
		}
		return size
	}
	for _, s := range want.Streams {
		check(strings.TrimPrefix(s.Path, "/"))
	}
	for i := range want.Files {
		want.Files[i].Size = check(want.Files[i].Path)
	}
	for _, lang := range slices.Sorted(maps.Keys(meta.Subtitles)) {
		check(path.Join(base, meta.Subtitles[lang]))
	}
	if want.ChaptersKey != "" {
		check(want.ChaptersKey)
	}
	if err != nil {
		return b2Asset{}, err
	}
	if len(missing) > 0 {
		return b2Asset{}, invalidB2("b2 ingest: missing in B2: %s", strings.Join(missing, ", "))
	}

	if want.ChaptersKey != "" {
		if err := readB2JSON(ctx, store, want.ChaptersKey, &want.Chapters); err != nil {
			return b2Asset{}, err
		}
		if err := validateB2Chapters(want.Chapters, want.Duration); err != nil {
			return b2Asset{}, err
		}
	}
	return want, nil
}

// validateB2Chapters rejects chapters that would be dropped or out of range.
func validateB2Chapters(chapters []TimedMetadata, duration int32) error {
	if len(chapters) == 0 {
		return invalidB2("b2 ingest: chapters_file has no chapters")
	}
	var errs []string
	for i, c := range chapters {
		if common.ContentTypes.Parse(c.ContentType) == nil {
			errs = append(errs, fmt.Sprintf("chapters[%d].content_type: unknown %q", i, c.ContentType))
		}
		if c.Timestamp < 0 || c.Timestamp > float64(duration) {
			errs = append(errs, fmt.Sprintf("chapters[%d].timestamp: %v is outside 0-%d", i, c.Timestamp, duration))
		}
	}
	if len(errs) > 0 {
		return invalidB2("b2 ingest: invalid chapters: %s", strings.Join(errs, "; "))
	}
	return nil
}

// b2AssetFromJSON validates the package JSON and resolves its paths under base.
func b2AssetFromJSON(base string, meta B2IngestJSON) (b2Asset, error) {
	var errs []string
	resolve := func(field, rel string) string {
		if rel == "" || strings.HasPrefix(rel, "/") || path.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, "../") {
			errs = append(errs, fmt.Sprintf("%s: invalid path %q", field, rel))
			return ""
		}
		return path.Join(base, rel)
	}

	if strings.TrimSpace(meta.Title) == "" {
		errs = append(errs, "title is empty")
	}
	durationMeta := IngestJSONMeta{Duration: meta.Duration}
	durationMeta.CalculateDuration()
	if durationMeta.DurationInS <= 0 {
		errs = append(errs, fmt.Sprintf("duration: invalid %q", meta.Duration))
	}
	if len(meta.Streams) == 0 {
		errs = append(errs, "streams is empty")
	}
	mediaType := strings.ToLower(meta.PrimaryMediaType)
	if mediaType != "" && mediaType != "video" && mediaType != "audio" {
		errs = append(errs, fmt.Sprintf("primary_media_type: %q is not video or audio", meta.PrimaryMediaType))
	}

	want := b2Asset{
		StoragePath:      base,
		Name:             meta.Title,
		Duration:         int32(durationMeta.DurationInS),
		MediabankenID:    null.NewString(meta.ID, meta.ID != ""),
		Source:           null.NewString(meta.Source, meta.Source != ""),
		PrimaryMediaType: null.NewString(mediaType, mediaType != ""),
	}

	seen := map[string]bool{}
	for i, s := range meta.Streams {
		key := resolve(fmt.Sprintf("streams[%d].path", i), s.Path)
		if key == "" {
			continue
		}
		if seen[key] {
			errs = append(errs, fmt.Sprintf("streams[%d].path: duplicate %q", i, s.Path))
		}
		seen[key] = true
		typ := s.Type
		if typ == "" {
			typ = common.TypeHLSCmaf
		}
		// The stream-proxy only serves HLS, and treats only index.m3u8 as the master.
		if typ != common.TypeHLSCmaf && typ != common.TypeHLSTS {
			errs = append(errs, fmt.Sprintf("streams[%d].type: %q is not hls_cmaf or hls_ts", i, s.Type))
		}
		if path.Base(key) != "index.m3u8" {
			errs = append(errs, fmt.Sprintf("streams[%d].path: master must be index.m3u8, got %q", i, s.Path))
		}
		if !b2KeyRegex.MatchString(key) {
			errs = append(errs, fmt.Sprintf("streams[%d].path: %q has characters outside [A-Za-z0-9._/-]", i, key))
		}
		want.Streams = append(want.Streams, b2Stream{
			// Leading slash like MediaPackage stream paths: it is the URL path.
			Path:              "/" + key,
			Type:              typ,
			ConfigurationID:   null.NewString(s.Configuration, s.Configuration != ""),
			AudioLanguages:    normalizeLanguages(s.AudioLanguages),
			SubtitleLanguages: normalizeLanguages(s.SubtitleLanguages),
		})
	}

	for i, f := range meta.Files {
		key := resolve(fmt.Sprintf("files[%d].path", i), f.Path)
		if key == "" {
			continue
		}
		if seen[key] {
			errs = append(errs, fmt.Sprintf("files[%d].path: duplicate %q", i, f.Path))
		}
		seen[key] = true
		if f.Mime == "" {
			errs = append(errs, fmt.Sprintf("files[%d].mime is empty", i))
		}
		want.Files = append(want.Files, b2File{
			Path:             key,
			MimeType:         f.Mime,
			AudioLanguage:    languageOrNull(f.AudioLanguage),
			SubtitleLanguage: languageOrNull(f.SubtitleLanguage),
			Resolution:       null.NewString(f.Resolution, f.Resolution != ""),
		})
	}

	for _, lang := range slices.Sorted(maps.Keys(meta.Subtitles)) {
		if lang == "" {
			errs = append(errs, "subtitles: empty language")
		}
		resolve("subtitles."+lang, meta.Subtitles[lang])
	}

	if meta.ChaptersFile != "" {
		want.ChaptersKey = resolve("chapters_file", meta.ChaptersFile)
	}

	if len(errs) > 0 {
		return b2Asset{}, invalidB2("b2 ingest: invalid package json: %s", strings.Join(errs, "; "))
	}
	return want, nil
}

// threeLetterLanguages are the languages whose code in the languages table is
// the three-letter one, although a two-letter code exists.
var threeLetterLanguages = map[string]string{
	"et": "est", // Estonian
	"ml": "mal", // Malayalam
}

// normalizeLanguage maps legacy codes (nor, eng) to languages.code like the
// AWS import does; other codes are kept as given.
func normalizeLanguage(code string) string {
	if mapped, ok := threeLetterLanguages[code]; ok {
		return mapped
	}
	if mapped, ok := utils.LegacyLanguageCode(code); ok {
		return mapped
	}
	return code
}

func normalizeLanguages(in []string) []string {
	out := make([]string, 0, len(in))
	for _, l := range in {
		out = append(out, normalizeLanguage(l))
	}
	return sortedUniq(out)
}

func languageOrNull(code string) null.String {
	code = normalizeLanguage(code)
	return null.NewString(code, code != "")
}

// unknownB2Languages lists the package's language codes missing from languages.
func unknownB2Languages(want b2Asset, known []string) []string {
	var codes []string
	for _, s := range want.Streams {
		codes = append(codes, s.AudioLanguages...)
		codes = append(codes, s.SubtitleLanguages...)
	}
	for _, f := range want.Files {
		if f.AudioLanguage.Valid {
			codes = append(codes, f.AudioLanguage.String)
		}
		if f.SubtitleLanguage.Valid {
			codes = append(codes, f.SubtitleLanguage.String)
		}
	}
	return slices.DeleteFunc(sortedUniq(codes), func(c string) bool { return slices.Contains(known, c) })
}

func sortedUniq(in []string) []string {
	out := slices.DeleteFunc(slices.Clone(in), func(s string) bool { return s == "" })
	slices.Sort(out)
	return slices.Compact(out)
}

// b2Plan lists the writes that bring an asset in line with its package.
type b2Plan struct {
	UpdateAsset   bool
	NewStreams    []b2Stream
	UpdateStreams []b2StreamUpdate
	DeleteStreams []int32
	NewFiles      []b2File
	UpdateFiles   []b2FileUpdate
	DeleteFiles   []int32
}

type b2StreamUpdate struct {
	ID           int32
	Stream       b2Stream
	MetaChanged  bool
	LangsChanged bool
}

type b2FileUpdate struct {
	ID   int32
	File b2File
}

func (p b2Plan) empty() bool {
	return !p.UpdateAsset && len(p.NewStreams) == 0 && len(p.UpdateStreams) == 0 && len(p.DeleteStreams) == 0 &&
		len(p.NewFiles) == 0 && len(p.UpdateFiles) == 0 && len(p.DeleteFiles) == 0
}

// planB2Sync compares an existing asset with its package. Streams and files
// are matched by path.
func planB2Sync(asset sqlc.AssetByStoragePathAndEncodingRow, streams []common.Stream, files []common.File, want b2Asset) b2Plan {
	var p b2Plan
	// Status is left as the editors set it.
	p.UpdateAsset = asset.Name != want.Name || asset.Duration != want.Duration ||
		asset.MediabankenID != want.MediabankenID || asset.Source != want.Source ||
		asset.PrimaryMediaType != want.PrimaryMediaType

	have := map[string]common.Stream{}
	for _, s := range streams {
		have[s.Path] = s
	}
	wanted := map[string]bool{}
	for _, w := range want.Streams {
		wanted[w.Path] = true
		h, ok := have[w.Path]
		if !ok {
			p.NewStreams = append(p.NewStreams, w)
			continue
		}
		u := b2StreamUpdate{
			ID:           int32(h.ID),
			Stream:       w,
			MetaChanged:  h.Type != w.Type || h.ConfigurationId != w.ConfigurationID,
			LangsChanged: !slices.Equal(sortedUniq(h.AudioLanguages), w.AudioLanguages) || !slices.Equal(sortedUniq(h.SubtitleLanguages), w.SubtitleLanguages),
		}
		if u.MetaChanged || u.LangsChanged {
			p.UpdateStreams = append(p.UpdateStreams, u)
		}
	}
	for _, s := range streams {
		if !wanted[s.Path] {
			p.DeleteStreams = append(p.DeleteStreams, int32(s.ID))
		}
	}

	haveFiles := map[string]common.File{}
	for _, f := range files {
		haveFiles[f.Path] = f
	}
	wantedFiles := map[string]bool{}
	for _, w := range want.Files {
		wantedFiles[w.Path] = true
		h, ok := haveFiles[w.Path]
		if !ok {
			p.NewFiles = append(p.NewFiles, w)
			continue
		}
		if h.MimeType != w.MimeType || h.AudioLanguage != w.AudioLanguage || h.SubtitleLanguage != w.SubtitleLanguage ||
			null.NewString(h.Resolution, h.Resolution != "") != w.Resolution || int64(h.Size) != w.Size ||
			h.Type != "video" || h.Storage != common.StorageB2 {
			p.UpdateFiles = append(p.UpdateFiles, b2FileUpdate{ID: int32(h.ID), File: w})
		}
	}
	for _, f := range files {
		if !wantedFiles[f.Path] {
			p.DeleteFiles = append(p.DeleteFiles, int32(f.ID))
		}
	}
	return p
}

// syncB2Asset creates the asset for a package, or updates the asset already
// imported from the same B2 folder, in one transaction.
func syncB2Asset(ctx context.Context, db *sql.DB, queries *sqlc.Queries, want b2Asset) (changed bool, assetID int32, err error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, 0, merry.Wrap(err)
	}
	defer func() {
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	q := queries.WithTx(tx)

	known, err := q.GetLanguageKeys(ctx)
	if err != nil {
		return false, 0, merry.Wrap(err)
	}
	if unknown := unknownB2Languages(want, known); len(unknown) > 0 {
		err = invalidB2("b2 ingest: unknown language codes: %s", strings.Join(unknown, ", "))
		return false, 0, err
	}

	// Serializes deliveries of the same folder, so two cannot both create it.
	if err = q.LockAssetStoragePath(ctx, want.StoragePath); err != nil {
		return false, 0, merry.Wrap(err)
	}

	existing, err := q.AssetByStoragePathAndEncoding(ctx, sqlc.AssetByStoragePathAndEncodingParams{
		MainStoragePath: want.StoragePath,
		EncodingVersion: common.EncodingVersionB2V1,
	})
	isNew := errors.Is(err, sql.ErrNoRows)
	if err != nil && !isNew {
		return false, 0, merry.Wrap(err)
	}

	var plan b2Plan
	status := existing.Status
	if isNew {
		status = null.StringFrom(string(common.StatusPublished))
		assetID, err = q.InsertAsset(ctx, sqlc.InsertAssetParams{
			Name:             want.Name,
			MediabankenID:    want.MediabankenID,
			Duration:         want.Duration,
			EncodingVersion:  null.StringFrom(common.EncodingVersionB2V1),
			MainStoragePath:  null.StringFrom(want.StoragePath),
			Status:           null.StringFrom(string(common.StatusPublished)),
			Source:           want.Source,
			PrimaryMediaType: want.PrimaryMediaType,
		})
		if err != nil {
			return false, 0, merry.Wrap(err)
		}
		plan = b2Plan{NewStreams: want.Streams, NewFiles: want.Files}
	} else {
		assetID = existing.ID
		streams, err2 := q.GetStreamsForAssets(ctx, []int{int(assetID)})
		if err2 != nil {
			return false, 0, merry.Wrap(err2)
		}
		files, err2 := q.GetFilesForAssets(ctx, []int{int(assetID)})
		if err2 != nil {
			return false, 0, merry.Wrap(err2)
		}
		plan = planB2Sync(existing, streams, files, want)
		if plan.empty() && want.Chapters == nil {
			err = tx.Rollback()
			return false, assetID, merry.Wrap(err)
		}
	}

	if err = applyB2Plan(ctx, q, assetID, status, want, plan); err != nil {
		return false, 0, err
	}
	if want.Chapters != nil {
		if err = replaceB2Chapters(ctx, q, assetID, want.Chapters); err != nil {
			return false, 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return false, 0, merry.Wrap(err)
	}
	return isNew || !plan.empty(), assetID, nil
}

// replaceB2Chapters replaces the chapters of this asset only. Unlike the
// asset.timedmetadata.delivered event, other assets with the vxID are untouched.
func replaceB2Chapters(ctx context.Context, q *sqlc.Queries, assetID int32, chapters []TimedMetadata) error {
	if err := q.ClearAssetTimedMetadata(ctx, null.IntFrom(int64(assetID))); err != nil {
		return merry.Wrap(err)
	}
	for _, c := range chapters {
		if err := ingestOneTimedMetadata(ctx, q, c, []int32{assetID}, nil); err != nil {
			return err
		}
	}
	return nil
}

func applyB2Plan(ctx context.Context, q *sqlc.Queries, assetID int32, status null.String, want b2Asset, p b2Plan) error {
	if p.UpdateAsset {
		err := q.UpdateAssetMetadata(ctx, sqlc.UpdateAssetMetadataParams{
			ID:               assetID,
			Name:             want.Name,
			Duration:         want.Duration,
			MediabankenID:    want.MediabankenID,
			Source:           want.Source,
			PrimaryMediaType: want.PrimaryMediaType,
			Status:           status,
		})
		if err != nil {
			return merry.Wrap(err)
		}
	}

	for _, id := range p.DeleteStreams {
		if err := deleteStreamLanguages(ctx, q, id); err != nil {
			return err
		}
		if err := q.DeleteAssetStream(ctx, id); err != nil {
			return merry.Wrap(err)
		}
	}
	for _, u := range p.UpdateStreams {
		if u.MetaChanged {
			err := q.UpdateAssetStream(ctx, sqlc.UpdateAssetStreamParams{ID: u.ID, Type: u.Stream.Type, ConfigurationID: u.Stream.ConfigurationID})
			if err != nil {
				return merry.Wrap(err)
			}
		}
		if u.LangsChanged {
			if err := deleteStreamLanguages(ctx, q, u.ID); err != nil {
				return err
			}
			if err := insertStreamLanguages(ctx, q, u.ID, u.Stream); err != nil {
				return err
			}
		}
	}
	for _, s := range p.NewStreams {
		id, err := q.InsertAssetStream(ctx, sqlc.InsertAssetStreamParams{
			AssetID:         assetID,
			Path:            s.Path,
			Url:             s.Path,
			Service:         common.StorageB2,
			Status:          string(common.StatusPublished),
			Type:            s.Type,
			ConfigurationID: s.ConfigurationID,
		})
		if err != nil {
			return merry.Wrap(err)
		}
		if err := insertStreamLanguages(ctx, q, id, s); err != nil {
			return err
		}
	}

	for _, id := range p.DeleteFiles {
		if err := q.DeleteAssetFile(ctx, id); err != nil {
			return merry.Wrap(err)
		}
	}
	for _, u := range p.UpdateFiles {
		err := q.UpdateAssetFile(ctx, sqlc.UpdateAssetFileParams{
			ID:                 u.ID,
			AudioLanguageID:    u.File.AudioLanguage,
			SubtitleLanguageID: u.File.SubtitleLanguage,
			Size:               u.File.Size,
			Resolution:         u.File.Resolution,
			MimeType:           u.File.MimeType,
			Type:               "video",
			Storage:            common.StorageB2,
		})
		if err != nil {
			return merry.Wrap(err)
		}
	}
	for _, f := range p.NewFiles {
		_, err := q.InsertAssetFile(ctx, sqlc.InsertAssetFileParams{
			AssetID:            assetID,
			AudioLanguageID:    f.AudioLanguage,
			SubtitleLanguageID: f.SubtitleLanguage,
			Size:               f.Size,
			Path:               f.Path,
			Resolution:         f.Resolution,
			MimeType:           f.MimeType,
			Type:               "video",
			Storage:            common.StorageB2,
		})
		if err != nil {
			return merry.Wrap(err)
		}
	}
	return nil
}

func deleteStreamLanguages(ctx context.Context, q *sqlc.Queries, streamID int32) error {
	if err := q.DeleteAssetStreamAudioLanguages(ctx, streamID); err != nil {
		return merry.Wrap(err)
	}
	if err := q.DeleteAssetStreamSubtitleLanguages(ctx, streamID); err != nil {
		return merry.Wrap(err)
	}
	return nil
}

func insertStreamLanguages(ctx context.Context, q *sqlc.Queries, streamID int32, s b2Stream) error {
	for _, l := range s.AudioLanguages {
		if _, err := q.InsertAssetStreamAudioLanguage(ctx, sqlc.InsertAssetStreamAudioLanguageParams{AssetstreamsID: streamID, LanguagesCode: l}); err != nil {
			return merry.Wrap(err)
		}
	}
	for _, l := range s.SubtitleLanguages {
		if _, err := q.InsertAssetStreamSubtitleLanguage(ctx, sqlc.InsertAssetStreamSubtitleLanguageParams{AssetstreamsID: streamID, LanguagesCode: l}); err != nil {
			return merry.Wrap(err)
		}
	}
	return nil
}
