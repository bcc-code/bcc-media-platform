package email

import (
	"fmt"
)

// Config are configurations options for the service
type Config struct {
	ResendAPIKey string
	FromEmail    string
}

// Service contains methods for sending emails
type Service struct {
	provider EmailProvider
}

// New returns a new service sending through Resend
func New(options Config) (*Service, error) {
	if options.ResendAPIKey == "" {
		return nil, fmt.Errorf("Resend API key is required")
	}
	return &Service{
		provider: NewResendProvider(options.ResendAPIKey, options.FromEmail),
	}, nil
}
