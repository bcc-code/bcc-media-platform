package loaders

import (
	"context"
	"testing"
	"time"

	"github.com/graph-gophers/dataloader/v7"
	"github.com/stretchr/testify/assert"
)

func TestLoaderCacheClearOnlyOwnKeys(t *testing.T) {
	ctx := context.Background()
	a := NewMemoryLoaderCache[int, string](ctx, "clear-test", time.Minute)
	b := NewMemoryLoaderCache[int, string](ctx, "clear-test", time.Minute)
	thunk := dataloader.Thunk[string](func() (string, error) { return "x", nil })

	a.Set(ctx, 1, thunk)
	b.Set(ctx, 1, thunk)

	a.Clear()

	_, okA := a.Get(ctx, 1)
	_, okB := b.Get(ctx, 1)
	assert.False(t, okA)
	assert.True(t, okB)
}
