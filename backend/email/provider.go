package email

import (
	"context"
)

// EmailProvider defines the interface that all email providers must implement
type EmailProvider interface {
	SendEmail(ctx context.Context, options SendOptions) error
}

