package model

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/cloudfront/sign"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeStreamSigner struct{ called string }

func (f *fakeStreamSigner) SignURL(p string, _ time.Duration, _ streamtoken.Provider) (string, time.Time, error) {
	f.called = "mediapackage"
	return "https://proxy" + p, time.Now(), nil
}

func (f *fakeStreamSigner) SignOriginURL(p string, _ time.Duration, _ streamtoken.Provider, origin streamtoken.Origin) (string, time.Time, error) {
	f.called = string(origin)
	return "https://proxy" + p, time.Now(), nil
}

type fakeCFSigner struct{}

func (fakeCFSigner) SignWithPolicy(u string, _ *sign.Policy) (string, error) { return u + "?cf", nil }

type fakeOriginSigner struct{ resource string }

func (f *fakeOriginSigner) SignRawQuery(resource string, _ time.Duration) (string, error) {
	f.resource = resource
	return "iov", nil
}

func TestStreamFromB2(t *testing.T) {
	signer := &fakeStreamSigner{}
	s, err := StreamFrom(context.Background(), signer, &common.Stream{
		Path: "/T-1/cmaf/index.m3u8", Service: "b2", Type: common.TypeHLSCmaf, EncodingVersion: common.EncodingVersionB2V1,
	}, streamtoken.ProviderCloudFront)
	require.NoError(t, err)
	assert.Equal(t, "b2", signer.called)
	assert.True(t, s.Downloadable)

	_, err = StreamFrom(context.Background(), signer, &common.Stream{Path: "/out/v1/a/b/index.m3u8", Service: "mediapackage", EncodingVersion: "btv"}, "")
	require.NoError(t, err)
	assert.Equal(t, "mediapackage", signer.called)
}

func TestFileFromStorage(t *testing.T) {
	b2 := &fakeOriginSigner{}
	signers := FileSigners{CloudFront: fakeCFSigner{}, CloudFrontDomain: "files.example.com", Origins: map[string]FileOrigin{
		common.StorageB2: {Signer: b2, Domain: "b2.example.com"},
	}}

	f := FileFrom(context.Background(), signers, &common.File{Path: "T-1/mux/a.mp4", Storage: common.StorageB2})
	require.NotNil(t, f)
	assert.Equal(t, "https://b2.example.com/T-1/mux/a.mp4", b2.resource)
	assert.Equal(t, "https://b2.example.com/T-1/mux/a.mp4?iov", f.URL)

	f = FileFrom(context.Background(), signers, &common.File{Path: "/T-1/mux/a.mp4", Storage: "s3_assets"})
	require.NotNil(t, f)
	assert.True(t, strings.HasPrefix(f.URL, "https://files.example.com/T-1/mux/a.mp4?cf"))

	signers.Origins[common.StorageB2] = FileOrigin{Domain: "b2.example.com"}
	assert.Nil(t, FileFrom(context.Background(), signers, &common.File{Path: "T-1/mux/a.mp4", Storage: common.StorageB2}))
}
