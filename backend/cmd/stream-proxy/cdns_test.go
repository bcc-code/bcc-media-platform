package main

import (
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
	"github.com/stretchr/testify/assert"
)

// Every encoding's CDN must be configured here, or its streams get a 400.
func TestEncodingCDNsAreConfigured(t *testing.T) {
	names := map[streamtoken.CDN]bool{}
	for _, c := range getEnvConfig().CDNs {
		names[c.Name] = true
	}
	for version, enc := range common.Encodings {
		assert.True(t, names[streamtoken.CDN(enc.CDN)], "encoding %q uses CDN %q, which the stream-proxy CDNs config does not define", version, enc.CDN)
	}
}
