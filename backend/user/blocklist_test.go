package user

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeHashLister []string

func (f fakeHashLister) ListBlockedUserHashes(context.Context) ([]string, error) { return f, nil }

func TestIdentityHash(t *testing.T) {
	// echo -n 12345 | sha256sum
	assert.Equal(t, "5994471abb01112afcc18159f6cc74b4f511b99806da59b3caf5a9c173cacfc5", IdentityHash("12345"))
}

func TestBlocklist(t *testing.T) {
	b := NewBlocklist(fakeHashLister{IdentityHash("12345"), IdentityHash("auth0|abc")})
	assert.False(t, b.IsBlocked("12345"), "empty before refresh")

	require.NoError(t, b.Refresh(context.Background()))
	assert.True(t, b.IsBlocked("12345"))
	assert.True(t, b.IsBlocked("auth0|xyz", "12345"))
	assert.True(t, b.IsBlocked("auth0|abc", ""))
	assert.False(t, b.IsBlocked("auth0|xyz", "999"))
	assert.False(t, b.IsBlocked("", ""))
}
