package asset

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/guregu/null.v4"
)

type fakeB2Store struct {
	objects map[string][]byte
	sizes   map[string]int64
}

func (f fakeB2Store) read(_ context.Context, key string) ([]byte, error) {
	b, ok := f.objects[key]
	if !ok {
		return nil, errors.New("not found: " + key)
	}
	return b, nil
}

func (f fakeB2Store) size(_ context.Context, key string) (int64, bool, error) {
	s, ok := f.sizes[key]
	return s, ok, nil
}

func validB2JSON() B2IngestJSON {
	return B2IngestJSON{
		ID:               "VX-1",
		Title:            "My title",
		Duration:         "00:01:30:00",
		Source:           "mediabanken",
		PrimaryMediaType: "video",
		Streams: []B2StreamMeta{{
			Path:              "cmaf/index.m3u8",
			Configuration:     "cmaf",
			AudioLanguages:    []string{"nor", "eng", "nor"},
			SubtitleLanguages: []string{"nor"},
		}},
		Files:     []IngestFileMeta{{Path: "mux/a_nor.mp4", Mime: "video/mp4", AudioLanguage: "nor", Resolution: "1920x1080"}},
		Subtitles: map[string]string{"nor": "subs/nor.vtt"},
	}
}

func TestB2AssetFromJSON(t *testing.T) {
	want, err := b2AssetFromJSON("TITLE-1", validB2JSON())
	require.NoError(t, err)

	assert.Equal(t, "TITLE-1", want.StoragePath)
	assert.Equal(t, int32(90), want.Duration)
	assert.Equal(t, null.StringFrom("VX-1"), want.MediabankenID)
	require.Len(t, want.Streams, 1)
	s := want.Streams[0]
	assert.Equal(t, "/TITLE-1/cmaf/index.m3u8", s.Path, "stream path is the URL path, with a leading slash")
	assert.Equal(t, common.TypeHLSCmaf, s.Type, "type defaults to hls_cmaf")
	assert.Equal(t, null.StringFrom("cmaf"), s.ConfigurationID)
	assert.Equal(t, []string{"en", "no"}, s.AudioLanguages, "legacy codes are mapped like the AWS import")
	assert.Equal(t, null.StringFrom("no"), want.Files[0].AudioLanguage)
	assert.Equal(t, null.StringFrom("video"), want.PrimaryMediaType)
	require.Len(t, want.Files, 1)
	assert.Equal(t, "TITLE-1/mux/a_nor.mp4", want.Files[0].Path)
	assert.False(t, want.Files[0].SubtitleLanguage.Valid, "empty language is NULL")
}

func TestB2AssetFromJSONRejects(t *testing.T) {
	cases := map[string]func(*B2IngestJSON){
		"no title":          func(m *B2IngestJSON) { m.Title = " " },
		"bad duration":      func(m *B2IngestJSON) { m.Duration = "90" },
		"no streams":        func(m *B2IngestJSON) { m.Streams = nil },
		"absolute path":     func(m *B2IngestJSON) { m.Streams[0].Path = "/cmaf/index.m3u8" },
		"parent path":       func(m *B2IngestJSON) { m.Files[0].Path = "../other/a.mp4" },
		"unclean path":      func(m *B2IngestJSON) { m.Files[0].Path = "mux//a.mp4" },
		"file without mime": func(m *B2IngestJSON) { m.Files[0].Mime = "" },
		"duplicate path":    func(m *B2IngestJSON) { m.Files[0].Path = "cmaf/index.m3u8" },
		"bad subtitle path": func(m *B2IngestJSON) { m.Subtitles["nor"] = "../x.vtt" },
		"dash stream":       func(m *B2IngestJSON) { m.Streams[0].Type = "dash" },
		"master not index":  func(m *B2IngestJSON) { m.Streams[0].Path = "cmaf/master.m3u8" },
		"hash in key":       func(m *B2IngestJSON) { m.Streams[0].Path = "Show#1/index.m3u8" },
		"bad media type":    func(m *B2IngestJSON) { m.PrimaryMediaType = "image" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			m := validB2JSON()
			mutate(&m)
			_, err := b2AssetFromJSON("TITLE-1", m)
			require.Error(t, err)
			assert.ErrorIs(t, err, ErrB2PackageInvalid, "invalid packages are not retried")
		})
	}
}

func TestB2AssetFromJSONAllowsDotsInNames(t *testing.T) {
	m := validB2JSON()
	m.Files[0].Path = "mux/WAIT...nor.mp4"
	_, err := b2AssetFromJSON("WAIT...-1", m)
	assert.NoError(t, err)
}

func TestLoadB2Package(t *testing.T) {
	raw, err := json.Marshal(validB2JSON())
	require.NoError(t, err)
	store := fakeB2Store{
		objects: map[string][]byte{"TITLE-1/pkg.json": raw},
		sizes: map[string]int64{
			"TITLE-1/cmaf/index.m3u8": 10,
			"TITLE-1/mux/a_nor.mp4":   1234,
			"TITLE-1/subs/nor.vtt":    5,
		},
	}

	want, err := loadB2Package(context.Background(), store, "/TITLE-1/pkg.json")
	require.NoError(t, err)
	assert.Equal(t, int64(1234), want.Files[0].Size, "size comes from B2")

	delete(store.sizes, "TITLE-1/subs/nor.vtt")
	_, err = loadB2Package(context.Background(), store, "TITLE-1/pkg.json")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TITLE-1/subs/nor.vtt")
	assert.ErrorIs(t, err, ErrB2PackageInvalid)

	_, err = loadB2Package(context.Background(), store, "pkg.json")
	assert.Error(t, err, "json must be in a folder")
}

func TestPlanB2Sync(t *testing.T) {
	want, err := b2AssetFromJSON("TITLE-1", validB2JSON())
	require.NoError(t, err)
	want.Files[0].Size = 1234

	asset := sqlc.AssetByStoragePathAndEncodingRow{
		ID: 7, Name: want.Name, Duration: want.Duration, MediabankenID: want.MediabankenID,
		Source: want.Source, PrimaryMediaType: want.PrimaryMediaType, Status: null.StringFrom("published"),
	}
	streams := []common.Stream{{
		ID: 1, Path: "/TITLE-1/cmaf/index.m3u8", Type: common.TypeHLSCmaf, ConfigurationId: null.StringFrom("cmaf"),
		AudioLanguages: []string{"no", "en"}, SubtitleLanguages: []string{"no"},
	}}
	files := []common.File{{
		ID: 2, Path: "TITLE-1/mux/a_nor.mp4", Type: "video", Storage: common.StorageB2, MimeType: "video/mp4",
		AudioLanguage: null.StringFrom("no"), Resolution: "1920x1080", Size: 1234,
	}}

	t.Run("unchanged", func(t *testing.T) {
		assert.True(t, planB2Sync(asset, streams, files, want).empty())
	})

	t.Run("unpublished by an editor stays unpublished", func(t *testing.T) {
		a := asset
		a.Status = null.StringFrom("unlisted")
		assert.True(t, planB2Sync(a, streams, files, want).empty())
	})

	t.Run("file stored elsewhere is moved to b2", func(t *testing.T) {
		f := []common.File{files[0]}
		f[0].Storage = common.StorageS3Assets
		p := planB2Sync(asset, streams, f, want)
		require.Len(t, p.UpdateFiles, 1)
	})

	t.Run("new audio track, new and removed file, renamed", func(t *testing.T) {
		w := want
		w.Name = "New title"
		w.Streams = []b2Stream{want.Streams[0]}
		w.Streams[0].AudioLanguages = []string{"de", "en", "no"}
		w.Files = []b2File{{Path: "TITLE-1/mux/b_deu.mp4", MimeType: "video/mp4", Size: 1}}

		p := planB2Sync(asset, streams, files, w)
		assert.True(t, p.UpdateAsset)
		require.Len(t, p.UpdateStreams, 1)
		assert.True(t, p.UpdateStreams[0].LangsChanged)
		assert.False(t, p.UpdateStreams[0].MetaChanged)
		assert.Empty(t, p.NewStreams)
		assert.Empty(t, p.DeleteStreams)
		require.Len(t, p.NewFiles, 1)
		assert.Equal(t, []int32{2}, p.DeleteFiles)
	})

	t.Run("stream replaced", func(t *testing.T) {
		w := want
		w.Streams = []b2Stream{{Path: "/TITLE-1/cmaf-v2/index.m3u8", Type: common.TypeHLSCmaf}}
		p := planB2Sync(asset, streams, files, w)
		assert.Len(t, p.NewStreams, 1)
		assert.Equal(t, []int32{1}, p.DeleteStreams)
	})

	t.Run("file size changed", func(t *testing.T) {
		w := want
		w.Files = []b2File{want.Files[0]}
		w.Files[0].Size = 999
		p := planB2Sync(asset, streams, files, w)
		require.Len(t, p.UpdateFiles, 1)
		assert.Equal(t, int32(2), p.UpdateFiles[0].ID)
	})
}

func TestNormalizeLanguagesEstonianMalayalam(t *testing.T) {
	assert.Equal(t, []string{"est", "mal", "no"}, normalizeLanguages([]string{"et", "ml", "est", "mal", "nor"}))
	assert.Equal(t, "mal", languageOrNull("ml").String)
}

func TestUnknownB2Languages(t *testing.T) {
	want, err := b2AssetFromJSON("TITLE-1", validB2JSON())
	require.NoError(t, err)
	assert.Empty(t, unknownB2Languages(want, []string{"no", "en"}))
	assert.Equal(t, []string{"en"}, unknownB2Languages(want, []string{"no"}))
}

func TestValidateB2Chapters(t *testing.T) {
	ok := []TimedMetadata{{ContentType: "speech", Timestamp: 0}, {ContentType: "song", Timestamp: 80}}
	assert.NoError(t, validateB2Chapters(ok, 90))

	assert.ErrorIs(t, validateB2Chapters(nil, 90), ErrB2PackageInvalid)
	assert.ErrorIs(t, validateB2Chapters([]TimedMetadata{{ContentType: "nonsense"}}, 90), ErrB2PackageInvalid)
	assert.ErrorIs(t, validateB2Chapters([]TimedMetadata{{ContentType: "speech", Timestamp: 91}}, 90), ErrB2PackageInvalid)
}

func TestLoadB2PackageReadsChapters(t *testing.T) {
	meta := validB2JSON()
	meta.ChaptersFile = "chapters.json"
	raw, err := json.Marshal(meta)
	require.NoError(t, err)
	chapters, err := json.Marshal([]TimedMetadata{{ContentType: "speech", Timestamp: 10, Title: "Intro"}})
	require.NoError(t, err)
	store := fakeB2Store{
		objects: map[string][]byte{"TITLE-1/pkg.json": raw, "TITLE-1/chapters.json": chapters},
		sizes: map[string]int64{
			"TITLE-1/cmaf/index.m3u8": 1, "TITLE-1/mux/a_nor.mp4": 1, "TITLE-1/subs/nor.vtt": 1, "TITLE-1/chapters.json": 1,
		},
	}

	want, err := loadB2Package(context.Background(), store, "TITLE-1/pkg.json")
	require.NoError(t, err)
	require.Len(t, want.Chapters, 1)
	assert.Equal(t, "Intro", want.Chapters[0].Title)

	store.objects["TITLE-1/chapters.json"] = []byte(`[{"content_type":"nonsense","timestamp":1}]`)
	_, err = loadB2Package(context.Background(), store, "TITLE-1/pkg.json")
	assert.ErrorIs(t, err, ErrB2PackageInvalid, "bad chapters reject the package before anything is written")
}
