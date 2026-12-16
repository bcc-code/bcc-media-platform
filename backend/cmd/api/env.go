package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"strings"
	"time"

	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/pubsub"
	"github.com/bcc-code/bcc-media-platform/backend/unleash"

	"github.com/bcc-code/bcc-media-platform/backend/bmm"
	"github.com/bcc-code/bcc-media-platform/backend/liveapp"

	"github.com/bcc-code/bcc-media-platform/backend/analytics"

	"github.com/bcc-code/bcc-media-platform/backend/email"
	"github.com/bcc-code/bcc-media-platform/backend/log"

	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/utils"

	"github.com/bcc-code/bcc-media-platform/backend/members"
	"github.com/bcc-code/bcc-media-platform/backend/search"

	"github.com/bcc-code/bcc-media-platform/backend/auth0"
	"github.com/joho/godotenv"
	"github.com/samber/lo"
)

type env string

// Production checks if env is production
func (e env) Production() bool {
	switch e {
	case "development", "test":
		return false
	}
	return true
}

var environment = env(os.Getenv("ENVIRONMENT"))

// parseDuration returns zero for an empty or unparseable value, leaving the
// consumer to apply its own default.
func parseDuration(raw string) time.Duration {
	if raw == "" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		log.L.Warn().Str("value", raw).Msg("Ignoring unparseable duration in config")
		return 0
	}
	return d
}

// splitAndTrim splits a comma-separated env value into trimmed, non-empty entries
func splitAndTrim(raw string) []string {
	var out []string
	for _, s := range strings.Split(raw, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

type envConfig struct {
	Members       members.Config
	DB            utils.DatabaseConfig
	Search        search.Config
	Port          string
	Auth0         auth0.Config
	CDNConfig     cdnConfig
	StreamProxy   streamProxyConfig
	Secrets       serviceSecrets
	Redis         utils.RedisConfig
	AWS           awsConfig
	Tracing       utils.TracingConfig
	AnalyticsSalt string
	Email         email.Config
	Redirect      *redirectConfig
	Analytics     analytics.Config
	Unleash       unleash.MetricsConfig
	BMM           bmm.Config
	PubSub        pubsub.Config
	Admin         adminConfig
	LiveApp       liveapp.Config
}

// adminConfig configures the admin API's own auth: /auth/* endpoints proxy
// logins to Directus and mint this service's own tokens.
type adminConfig struct {
	// DirectusURL is the base URL of the Directus instance logins are
	// proxied to.
	DirectusURL string
	// JWTSecret is the HS256 key for access tokens THIS service mints.
	JWTSecret string
	// CORSOrigins is the explicit allowlist for the admin endpoints —
	// credentials-mode CORS forbids wildcards.
	CORSOrigins []string
	// SecureCookie sets the Secure attribute on the refresh cookie. Default
	// true; only the literal env value "false" opts out (local http dev).
	SecureCookie bool
	// WebAppURL is the web app's base URL, for links in admin search results.
	WebAppURL string
}

type cdnConfig struct {
	ImageCDNDomain    string
	Vod2Domain        string
	FilesDomain       string
	AWSSigningKeyPath string
	AWSSigningKeyID   string
	// FileCDNs sign download files by assetfiles.storage; other files use FilesDomain.
	FileCDNs []fileCDNConfig
}

// streamProxyConfig is what the API needs to mint stream-proxy URLs (HS256 JWT
// on the proxy's public host). It satisfies streamtoken.Config.
type streamProxyConfig struct {
	JWTSecret string
	JWTIssuer string
	Domain    string
}

func (c streamProxyConfig) GetStreamJWTSecret() string   { return c.JWTSecret }
func (c streamProxyConfig) GetStreamJWTIssuer() string   { return c.JWTIssuer }
func (c streamProxyConfig) GetStreamProxyDomain() string { return c.Domain }

type awsConfig struct {
	TempBucket string // Things put here are automatically removed
	Region     string
}

type serviceSecrets struct {
	// Directus is the shared secret used as the `x-api-key` for the /admin
	// endpoint (server-to-server calls from Directus).
	Directus string
}

type redirectConfig struct {
	JWTPrivateKeyRaw string
	jwtPrivateKey    *rsa.PrivateKey
	KeyID            string
}

func toPrivateKey(key string) *rsa.PrivateKey {
	var privateKey *rsa.PrivateKey
	if environment.Production() || key != "" {
		// Parse the RSA Private KEY. The key should be in the pem format as delivered by Terraform
		block, _ := pem.Decode([]byte(key))
		if block == nil {
			panic(merry.New("Unable to parse PEM key, likely not set (REDIRECT_JWT_KEY)"))
		}

		var err error
		privateKey, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			panic(merry.Wrap(err, merry.WithMessage("Unable to parse JWT private key (REDIRECT_JWT_KEY)")))
		}
	} else {
		privateKey, _ = rsa.GenerateKey(rand.Reader, 2048)
	}
	return privateKey
}

// GetPrivateKey returns the parsed private key
func (r *redirectConfig) GetPrivateKey() *rsa.PrivateKey {
	if r.jwtPrivateKey == nil {
		r.jwtPrivateKey = toPrivateKey(r.JWTPrivateKeyRaw)
	}
	return r.jwtPrivateKey
}

// GetVOD2Domain returns the configured VOD2Domain
func (c cdnConfig) GetVOD2Domain() string {
	return c.Vod2Domain
}

// GetFilesCDNDomain returns the configured FilesCDNDomain
func (c cdnConfig) GetFilesCDNDomain() string {
	return c.FilesDomain
}

// fileCDNConfig is the ioriver host, with its own key pair, for download files
// of one assetfiles.storage.
type fileCDNConfig struct {
	Storage        string
	Domain         string
	IoriverSigning ioriverSigningConfig
}

type ioriverSigningConfig struct {
	KeyPath             string
	CloudFrontKeyID     string
	FastlyKeyID         string
	AkamaiKeyID         string
	AkamaiEncryptionKey string
}

func (c ioriverSigningConfig) GetAwsSigningKeyPath() string   { return c.KeyPath }
func (c ioriverSigningConfig) GetAwsSigningKeyID() string     { return c.CloudFrontKeyID }
func (c ioriverSigningConfig) GetFastlySigningKeyID() string  { return c.FastlyKeyID }
func (c ioriverSigningConfig) GetAkamaiSigningKeyID() string  { return c.AkamaiKeyID }
func (c ioriverSigningConfig) GetAkamaiEncryptionKey() string { return c.AkamaiEncryptionKey }

// GetAwsSigningKeyPath returns the path to the AWS signing key
func (c cdnConfig) GetAwsSigningKeyPath() string {
	return c.AWSSigningKeyPath
}

// GetAwsSigningKeyID returns the AWS signing key
func (c cdnConfig) GetAwsSigningKeyID() string {
	return c.AWSSigningKeyID
}

// GetTempStorageBucket returns the temporary storage bucket
func (a awsConfig) GetTempStorageBucket() string {
	return a.TempBucket
}

func getEnvConfig() envConfig {
	err := godotenv.Load("backend/cmd/api/.env")
	if err == nil {
		log.L.Warn().Msg("Loaded backend/cmd/api/.env file")
	}

	err = godotenv.Load(".env")
	if err == nil {
		log.L.Warn().Msg("Loaded .env file")
	}

	aud := lo.Map(strings.Split(os.Getenv("AUTH0_AUDIENCES"), ","),
		func(s string, _ int) string {
			return strings.TrimSpace(s)
		},
	)

	return envConfig{
		Members: members.Config{
			Domain: os.Getenv("MEMBERS_API_DOMAIN"),
		},
		DB: utils.DatabaseConfig{
			ConnectionString:   os.Getenv("DB_CONNECTION_STRING"),
			MaxConnections:     utils.AsIntOrNil(os.Getenv("DB_MAX_CONS")),
			MaxIdleConnections: utils.AsIntOrNil(os.Getenv("DB_MAX_IDLE_CONS")),
		},
		Auth0: auth0.Config{
			ClientID:           os.Getenv("AUTH0_CLIENT_ID"),
			ClientSecret:       os.Getenv("AUTH0_CLIENT_SECRET"),
			Domain:             os.Getenv("AUTH0_DOMAIN"),
			Audiences:          aud,
			ManagementAudience: os.Getenv("AUTH0_MANAGEMENT_AUDIENCE"),
		},
		AWS: awsConfig{
			TempBucket: os.Getenv("AWS_TEMP_BUCKET"),
			Region:     os.Getenv("AWS_DEFAULT_REGION"),
		},
		Port: os.Getenv("PORT"),
		Search: search.Config{
			Elastic: search.ElasticConfig{
				CloudID: os.Getenv("ELASTIC_CLOUDID"),
				ApiKey:  os.Getenv("ELASTIC_APIKEY"),

				URL:      os.Getenv("ELASTIC_URL"),
				Username: os.Getenv("ELASTIC_USERNAME"),
				Password: os.Getenv("ELASTIC_PASSWORD"),
			},
		},
		CDNConfig: cdnConfig{
			ImageCDNDomain:    os.Getenv("IMAGE_CDN_DOMAIN"),
			Vod2Domain:        os.Getenv("VOD2_CDN_DOMAIN"),
			FilesDomain:       os.Getenv("FILES_CDN_DOMAIN"),
			AWSSigningKeyID:   os.Getenv("CF_SIGNING_KEY_ID"),
			AWSSigningKeyPath: os.Getenv("CF_SIGNING_KEY_PATH"),
			FileCDNs: []fileCDNConfig{
				{
					Storage: common.StorageB2,
					Domain:  os.Getenv("B2_CDN_DOMAIN"),
					IoriverSigning: ioriverSigningConfig{
						KeyPath:             os.Getenv("B2_IORIVER_SIGNING_KEY_PATH"),
						CloudFrontKeyID:     os.Getenv("B2_IORIVER_CLOUDFRONT_KEY_ID"),
						FastlyKeyID:         os.Getenv("B2_IORIVER_FASTLY_KEY_ID"),
						AkamaiKeyID:         os.Getenv("B2_IORIVER_AKAMAI_KEY_ID"),
						AkamaiEncryptionKey: os.Getenv("B2_IORIVER_AKAMAI_ENCRYPTION_KEY"),
					},
				},
			},
		},
		StreamProxy: streamProxyConfig{
			JWTSecret: os.Getenv("STREAM_JWT_SECRET"),
			JWTIssuer: os.Getenv("STREAM_JWT_ISSUER"),
			Domain:    os.Getenv("STREAM_PROXY_DOMAIN"),
		},
		Secrets: serviceSecrets{
			Directus: os.Getenv("SERVICE_SECRET_DIRECTUS"),
		},
		Admin: adminConfig{
			DirectusURL:  os.Getenv("DIRECTUS_URL"),
			JWTSecret:    os.Getenv("ADMIN_JWT_SECRET"),
			CORSOrigins:  splitAndTrim(os.Getenv("ADMIN_CORS_ORIGINS")),
			SecureCookie: os.Getenv("ADMIN_COOKIE_SECURE") != "false",
			WebAppURL:    lo.Ternary(os.Getenv("WEB_APP_URL") != "", os.Getenv("WEB_APP_URL"), "https://app.bcc.media"),
		},
		LiveApp: liveapp.ConfigFromEnv(),
		Redis: utils.RedisConfig{
			Address:  os.Getenv("REDIS_ADDRESS"),
			Username: os.Getenv("REDIS_USERNAME"),
			Password: os.Getenv("REDIS_PASSWORD"),
			Database: utils.AsInt(os.Getenv("REDIS_DATABASE")),
		},
		Tracing: utils.TracingConfig{
			UptraceDSN:        os.Getenv("UPTRACE_DSN"),
			SamplingFrequency: os.Getenv("TRACE_SAMPLING_FREQUENCY"),
			TracePrettyPrint:  os.Getenv("TRACE_PRETTY"),
		},
		Email: email.Config{
			ResendAPIKey: os.Getenv("RESEND_API_KEY"),
			FromEmail:    os.Getenv("EMAIL_FROM"),
		},
		Redirect: &redirectConfig{
			JWTPrivateKeyRaw: os.Getenv("REDIRECT_JWT_KEY"),
			KeyID:            os.Getenv("REDIRECT_JWT_KEY_ID"),
		},
		AnalyticsSalt: os.Getenv("ANALYTICS_SALT"),
		Analytics: analytics.Config{
			DataPlane: os.Getenv("RUDDERSTACK_DATA_PLANE_URL"),
			WriteKey:  os.Getenv("RUDDERSTACK_WRITE_KEY"),
			Verbose:   strings.ToLower(os.Getenv("RUDDERSTACK_VERBOSE")) == "true",
		},
		Unleash: unleash.MetricsConfig{
			URL:      os.Getenv("UNLEASH_URL"),
			Token:    os.Getenv("UNLEASH_TOKEN"),
			AppName:  os.Getenv("UNLEASH_APP_NAME"),
			Interval: parseDuration(os.Getenv("UNLEASH_METRICS_INTERVAL")),
			Disabled: strings.ToLower(os.Getenv("UNLEASH_METRICS_DISABLED")) == "true",
		},
		BMM: bmm.Config{
			Auth0BaseURL: os.Getenv("BMM_AUTH0_BASE_URL"),
			ClientID:     os.Getenv("BMM_CLIENT_ID"),
			ClientSecret: os.Getenv("BMM_CLIENT_SECRET"),
			Audience:     os.Getenv("BMM_AUDIENCE"),
			BaseURL:      os.Getenv("BMM_BASE_URL"),
			Debug:        os.Getenv("BMM_DEBUG") == "true",
		},
		PubSub: pubsub.Config{
			PubSubProjectID: os.Getenv("PUBSUB_PROJECT_ID"),
			PubSubTopicID:   os.Getenv("PUBSUB_TOPIC_ID"),
		},
	}
}
