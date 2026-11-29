package email

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNew(t *testing.T) {
	service, err := New(Config{ResendAPIKey: "test_resend_key", FromEmail: "test@example.com"})
	require.NoError(t, err)
	_, ok := service.provider.(*ResendProvider)
	assert.True(t, ok)
}

func TestNewRequiresResendKey(t *testing.T) {
	_, err := New(Config{FromEmail: "test@example.com"})
	assert.EqualError(t, err, "Resend API key is required")
}
