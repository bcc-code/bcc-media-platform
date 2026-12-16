package asset

import (
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// B2Config is a B2 application key for the bucket with packaged material.
type B2Config struct {
	Endpoint string
	Region   string
	KeyID    string
	AppKey   string
	Bucket   string
}

// Configured reports whether every setting is present.
func (c B2Config) Configured() bool {
	return c.Endpoint != "" && c.Region != "" && c.KeyID != "" && c.AppKey != "" && c.Bucket != ""
}

// NewB2Client returns an S3 client for B2, or nil when not configured.
func NewB2Client(c B2Config) *s3.Client {
	if !c.Configured() {
		return nil
	}
	return s3.New(s3.Options{
		Region:       c.Region,
		BaseEndpoint: aws.String(c.Endpoint),
		Credentials:  credentials.NewStaticCredentialsProvider(c.KeyID, c.AppKey, ""),
		UsePathStyle: true,
	})
}
