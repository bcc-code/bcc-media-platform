package asset

import (
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/stretchr/testify/assert"
)

func TestRelinkProblems(t *testing.T) {
	good := sqlc.ListAssetRelinksRow{Targets: 1, ToStreams: 1, FromDuration: 45, ToDuration: 45, FromFiles: 2, ToFiles: 2}
	assert.Empty(t, relinkProblems(good, false))

	rounded := good
	rounded.ToDuration = 44
	assert.Empty(t, relinkProblems(rounded, false))

	bad := sqlc.ListAssetRelinksRow{Targets: 2, FromDuration: 45, ToDuration: 40, FromFiles: 2, ToFiles: 1,
		MissingAudio: []string{"de", "no"}, MissingSubtitles: []string{"en"}}
	assert.Equal(t, []string{
		"2 possible targets", "target has no streams", "duration 45s, target 40s",
		"target lacks audio: de, no", "target lacks subtitles: en", "2 download files, target 1",
	}, relinkProblems(bad, false))
	// Going back must work even if the B2 asset has more than the old one.
	assert.Equal(t, []string{"2 possible targets", "target has no streams"}, relinkProblems(bad, true))
}
