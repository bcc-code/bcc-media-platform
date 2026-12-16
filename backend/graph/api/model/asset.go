package model

import (
	"context"
	"net/url"
	"path"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/cloudfront/sign"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
)

type fileSigner interface {
	SignWithPolicy(string, *sign.Policy) (string, error)
}

type originFileSigner interface {
	SignRawQuery(resource string, duration time.Duration) (string, error)
}

type streamURLSigner interface {
	SignURL(streamPath string, ttl time.Duration, provider streamtoken.Provider) (string, time.Time, error)
	SignOriginURL(streamPath string, ttl time.Duration, provider streamtoken.Provider, origin streamtoken.Origin) (string, time.Time, error)
}

// FileOrigin signs download files of one assetfiles.storage on its CDN host.
type FileOrigin struct {
	// Signer is nil when the origin is not configured; its files are left out.
	Signer originFileSigner
	Domain string
}

// FileSigners signs download files: by storage in Origins, else CloudFront.
type FileSigners struct {
	CloudFront       fileSigner
	CloudFrontDomain string
	Origins          map[string]FileOrigin
}

const fileURLExpiresAfter = 3 * time.Hour

func (s FileSigners) sign(file *common.File) (string, bool) {
	if o, ok := s.Origins[file.Storage]; ok {
		if o.Signer == nil || o.Domain == "" {
			return "", false
		}
		u := url.URL{Scheme: "https", Host: o.Domain, Path: file.Path}
		q, err := o.Signer.SignRawQuery(u.String(), fileURLExpiresAfter)
		if err != nil {
			panic(err)
		}
		return u.String() + "?" + q, true
	}

	u := url.URL{Scheme: "https", Host: s.CloudFrontDomain, Path: file.Path}
	policy := sign.NewCannedPolicy(u.String(), time.Now().Add(fileURLExpiresAfter))
	signed, err := s.CloudFront.SignWithPolicy(u.String(), policy)
	if err != nil {
		panic(err)
	}
	return signed, true
}

// FileFrom converts AssetFile rows to the GQL equivalents. Returns nil when the
// file's storage has no configured signer.
func FileFrom(_ context.Context, signers FileSigners, file *common.File) *File {
	signed, ok := signers.sign(file)
	if !ok {
		return nil
	}

	var subLang *string
	if file.SubtitleLanguage.Valid {
		l := file.SubtitleLanguage.String
		subLang = &l
	}

	return &File{
		ID:               strconv.Itoa(file.ID),
		URL:              signed,
		FileName:         path.Base(file.Path),
		AudioLanguage:    file.AudioLanguage.String,
		SubtitleLanguage: subLang,
		VideoLanguage:    file.VideoLanguage.Ptr(),
		MimeType:         file.MimeType,
		Resolution:       &file.Resolution,
		Size:             file.Size,
	}
}

const streamUrlExpiresAfter = 6 * time.Hour

// StreamFrom converts AssetFile rows to the GQL equivalents. The signer mints
// a stream-proxy URL with an HS256 JWT; the proxy validates the JWT and signs
// the upstream CDN request itself.
func StreamFrom(_ context.Context, signer streamURLSigner, stream *common.Stream, provider streamtoken.Provider) (*Stream, error) {
	enc, static := common.Encodings[stream.EncodingVersion]
	var signedURL string
	var expiresAt time.Time
	var err error
	if static {
		signedURL, expiresAt, err = signer.SignOriginURL(stream.Path, streamUrlExpiresAfter, provider, streamtoken.Origin(enc.Origin))
	} else {
		signedURL, expiresAt, err = signer.SignURL(stream.Path, streamUrlExpiresAfter, provider)
	}
	if err != nil {
		return nil, err
	}

	return &Stream{
		ID:                strconv.Itoa(stream.ID),
		URL:               signedURL,
		ExpiresAt:         expiresAt.Format(time.RFC3339),
		AudioLanguages:    stream.AudioLanguages,
		SubtitleLanguages: stream.SubtitleLanguages,
		Type:              StreamType(stream.Type),
		Downloadable:      stream.Service == "mediapackage" || enc.Downloadable,
		PrimaryMediaType:  PrimaryMediaType(stream.PrimaryMediaType),
	}, nil
}
