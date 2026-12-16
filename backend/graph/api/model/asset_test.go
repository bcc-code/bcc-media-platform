package model

import (
	"context"
	"testing"
	"time"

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

type fakeCDNSigner struct {
	resource string
	query    string
}

func (f *fakeCDNSigner) SignRawQuery(resource string, _ time.Duration) (string, error) {
	f.resource = resource
	return f.query, nil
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
	b2 := &fakeCDNSigner{query: "iov"}
	s3 := &fakeCDNSigner{query: "cf"}
	signers := FileSigners{Default: common.StorageS3Assets, CDNs: map[string]FileCDN{
		common.StorageS3Assets: {Signer: s3, Domain: "files.example.com"},
		common.StorageB2:       {Signer: b2, Domain: "b2.example.com"},
	}}

	f := FileFrom(context.Background(), signers, &common.File{Path: "T-1/mux/a.mp4", Storage: common.StorageB2})
	require.NotNil(t, f)
	assert.Equal(t, "https://b2.example.com/T-1/mux/a.mp4", b2.resource)
	assert.Equal(t, "https://b2.example.com/T-1/mux/a.mp4?iov", f.URL)

	f = FileFrom(context.Background(), signers, &common.File{Path: "/T-1/mux/a.mp4", Storage: common.StorageS3Assets})
	require.NotNil(t, f)
	assert.Equal(t, "https://files.example.com/T-1/mux/a.mp4?cf", f.URL)

	f = FileFrom(context.Background(), signers, &common.File{Path: "/T-1/mux/a.mp4", Storage: "legacy"})
	require.NotNil(t, f)
	assert.Equal(t, "https://files.example.com/T-1/mux/a.mp4?cf", f.URL, "unknown storage uses the default CDN")

	signers.CDNs[common.StorageB2] = FileCDN{Domain: "b2.example.com"}
	assert.Nil(t, FileFrom(context.Background(), signers, &common.File{Path: "T-1/mux/a.mp4", Storage: common.StorageB2}))
}
