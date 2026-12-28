package graph

import (
	"context"
	"net/url"
	"testing"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type previewStreamConfig struct{}

func (previewStreamConfig) GetStreamJWTSecret() string   { return "secret" }
func (previewStreamConfig) GetStreamJWTIssuer() string   { return "" }
func (previewStreamConfig) GetStreamProxyDomain() string { return "stream.example.com" }

func TestPreviewAsset(t *testing.T) {
	signer, err := streamtoken.NewSigner(previewStreamConfig{})
	require.NoError(t, err)
	r := &previewResolver{&Resolver{StreamURLSigner: signer}}

	t.Run("b2 is signed for the stream-proxy", func(t *testing.T) {
		const path = "/TITLE-1/cmaf/index.m3u8"
		asset, err := r.previewAsset(context.Background(), common.Stream{
			Path: path, Url: path, Type: common.TypeHLSCmaf, EncodingVersion: common.EncodingVersionB2V1,
		})
		require.NoError(t, err)
		assert.Equal(t, common.TypeHLSCmaf, asset.Type)

		u, err := url.Parse(asset.URL)
		require.NoError(t, err)
		assert.Equal(t, "https://stream.example.com"+path, u.Scheme+"://"+u.Host+u.Path)

		validator, err := streamtoken.NewValidator("secret", "")
		require.NoError(t, err)
		claims, err := validator.Validate(u.Query().Get("jwt"))
		require.NoError(t, err)
		assert.Equal(t, streamtoken.CDN("b2"), claims.CDN)
		assert.Equal(t, "/TITLE-1/cmaf/", claims.Base)
	})

	t.Run("mediapackage url is unchanged", func(t *testing.T) {
		const stored = "https://vod.example.com/out/v1/a/b/index.m3u8"
		asset, err := r.previewAsset(context.Background(), common.Stream{
			Path: "/out/v1/a/b/index.m3u8", Url: stored, Type: common.TypeHLSCmaf, EncodingVersion: "btv",
		})
		require.NoError(t, err)
		assert.Equal(t, stored, asset.URL)
	})
}
