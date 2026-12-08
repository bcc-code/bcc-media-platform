package graph

import (
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/stretchr/testify/assert"
)

func TestRedactAuditArgs(t *testing.T) {
	args := map[string]any{"id": " 12345 ", "note": "ticket 42"}

	got := redactAuditArgs("gdpr.scrubUser", args)
	assert.Equal(t, user.IdentityHash("12345"), got["id"])
	assert.Equal(t, "ticket 42", got["note"])
	assert.Equal(t, " 12345 ", args["id"], "input must not be mutated")

	assert.Equal(t, args, redactAuditArgs("gdpr.unblockUser", args))
}

func TestActorLabel(t *testing.T) {
	assert.Equal(t, "unknown", actorLabel(nil))
	assert.Equal(t, "a@b.c", actorLabel(&Principal{email: "a@b.c", apiKeyName: "k"}))
	assert.Equal(t, "k (jane)", actorLabel(&Principal{apiKeyName: "k", userHeader: "jane"}))
	assert.Equal(t, "k", actorLabel(&Principal{apiKeyName: "k"}))
}
