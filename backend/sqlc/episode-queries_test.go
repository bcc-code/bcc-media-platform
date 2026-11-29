package sqlc

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

// listEpisodes reads mediaitems_view_v2 and getEpisodes reads mediaitems_by_episodes_v2,
// so sqlc infers different nullability and the rows can't share a mapper; keep their columns in sync.
func TestListAndGetEpisodesSelectSameColumns(t *testing.T) {
	names := func(v any) []string {
		rt := reflect.TypeOf(v)
		var out []string
		for i := 0; i < rt.NumField(); i++ {
			out = append(out, rt.Field(i).Name)
		}
		return out
	}
	assert.Equal(t, names(getEpisodesRow{}), names(listEpisodesRow{}))
}
