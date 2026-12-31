package tests

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bcc-code/bcc-media-platform/backend/asset"
	"github.com/bcc-code/bcc-media-platform/backend/cmd/jobs/server"
	"github.com/bcc-code/bcc-media-platform/backend/events"
	"github.com/bcc-code/bcc-media-platform/backend/pubsub"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	cloudevents "github.com/cloudevents/sdk-go/v2"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/stretchr/testify/require"
)

type objectResponse func(*http.Request) (*http.Response, error)

func (f objectResponse) Do(r *http.Request) (*http.Response, error) { return f(r) }

func objectClient(t *testing.T, path string, status int, body string) *s3.Client {
	t.Helper()
	calls := 0
	t.Cleanup(func() { require.Equal(t, 1, calls) })
	return s3.New(s3.Options{
		Region: "us-east-1", Credentials: aws.AnonymousCredentials{}, UsePathStyle: true, RetryMaxAttempts: 1,
		HTTPClient: objectResponse(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, http.MethodGet, r.Method)
			require.Equal(t, path, r.URL.Path)
			return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}),
	})
}

func deliverTimedMetadata(t *testing.T, queries *sqlc.Queries, vxID string, status int, body string) *httptest.ResponseRecorder {
	t.Helper()
	key := "timedmetadata/" + vxID + "/timedmetadata.json"
	services := server.ExternalServices{Queries: queries}
	if status != 0 {
		services.B2Client = objectClient(t, "/b2/"+key, status, body)
	}
	jobs := server.NewServer(services, server.ConfigData{B2Bucket: "b2", IngestBucket: "ingest"})
	e := cloudevents.NewEvent()
	e.SetSource(events.SourceMediaBanken)
	e.SetType(events.TypeAssetTimedMetadataDelivered)
	require.NoError(t, e.SetData(cloudevents.ApplicationJSON, events.AssetTimedMetadataDelivered{VXID: vxID, JSONPath: key}))
	msg := pubsub.Message{Message: pubsub.Msg{Data: base64.StdEncoding.EncodeToString(lo.Must(e.MarshalJSON()))}}
	resp := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(resp)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/message", bytes.NewReader(lo.Must(json.Marshal(msg))))
	jobs.ProcessMessage(c)
	return resp
}

func TestTimedMetadataDelivery(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		want    int
		message string
	}{
		{"invalid JSON", 200, "{", 200, "parse"},
		{"empty", 200, "[]", 200, "no timed metadata"},
		{"missing", 404, "<Error><Code>NoSuchKey</Code></Error>", 200, "not found in B2"},
		{"unavailable", 503, "<Error><Code>ServiceUnavailable</Code></Error>", 500, "read b2://"},
		{"unconfigured", 0, "", 500, "b2 ingest is not configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := deliverTimedMetadata(t, nil, "VX123", tc.status, tc.body)
			require.Equal(t, tc.want, resp.Code)
			require.Contains(t, resp.Body.String(), tc.message)
		})
	}
}

func TestAssetDeliveredChaptersUseS3(t *testing.T) {
	services := server.ExternalServices{S3Client: objectClient(t, "/ingest/asset/chapters.json", 200, "[]")}
	err := asset.IngestTimedMetadata(t.Context(), services, server.ConfigData{IngestBucket: "ingest"}, asset.IngestTimedMetadataParams{VXID: "VX123", JSONPath: "asset/chapters.json"})
	require.ErrorContains(t, err, "no timed metadata")
}
