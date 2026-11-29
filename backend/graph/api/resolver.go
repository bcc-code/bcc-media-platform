package graph

import (
	"context"
	"crypto/rsa"
	"database/sql"
	"fmt"
	"strconv"
	"sync"
	"time"

	"cloud.google.com/go/pubsub"
	"github.com/samber/lo"

	"github.com/bcc-code/bcc-media-platform/backend/auth0"
	"github.com/bcc-code/bcc-media-platform/backend/remotecache"

	"github.com/bcc-code/bcc-media-platform/backend/ratelimit"
	"github.com/cloudevents/sdk-go/v2/event/datacodec/json"
	"github.com/google/uuid"
	"github.com/sqlc-dev/pqtype"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bcc-code/bcc-media-platform/backend/email"
	"github.com/bcc-code/bcc-media-platform/backend/export"
	"github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	"github.com/bcc-code/bcc-media-platform/backend/liveapp"
	"github.com/bcc-code/bcc-media-platform/backend/loaders"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/memorycache"
	"github.com/gin-gonic/gin"
	"go.opentelemetry.io/otel"

	cache "github.com/Code-Hex/go-generics-cache"
	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/signing"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
	"github.com/bcc-code/bcc-media-platform/backend/unleash"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
)

// This file will not be regenerated automatically.
//
// It serves as dependency injection for your app, add any dependencies you require here.

const timestampContextKey = "GqlTimestamp"

const episodeContextKey = "EpisodeContext"

// maxConcurrentEpisodeResolves bounds how many ids are resolved at once.
//
// The ids argument comes straight from the client and previously got one
// goroutine each, with nothing to bound it: the complexity limit counts fields,
// not argument lengths. Realistic requests sit well under this, so they still
// resolve in a single wave and the dataloader still batches them into one round
// trip; only outsized ones are made to queue.
//
// Lives here rather than in schema.resolvers.go: gqlgen evicts non-resolver
// declarations from that file on every regeneration.
const maxConcurrentEpisodeResolves = 50

type searchProvider interface {
	SearchElastic(ctx *gin.Context, query common.SearchQuery, userToken string) (searchResult common.SearchResult, err error)
}

type analyticsService interface {
	SearchEvent(ctx *gin.Context, analyticsID string, query string, typeArg *string, searchProvider string, searchResult common.SearchResult, duration time.Duration, languages []string)
}

type bmmClient interface {
	SubmitAnswer(QuestionID string, AnsweredCorrectly bool, SelectedAnswerID string, PersonID string) error
}

// Resolver is the main struct for the GQL implementation
// It contains references to all external services and config
type Resolver struct {
	DB                    *sql.DB
	Queries               *sqlc.Queries
	Loaders               *loaders.BatchLoaders
	FilteredLoaders       func(ctx context.Context) *loaders.LoadersWithPermissions
	ProfileLoaders        func(ctx context.Context) *loaders.ProfileLoaders
	PersonalizedLoaders   func(ctx context.Context) *loaders.PersonalizedLoaders
	SearchService         searchProvider
	EmailService          *email.Service
	FileSigner            *signing.CloudFrontSigner
	StreamURLSigner       *streamtoken.Signer
	S3Client              *s3.Client
	APIConfig             apiConfig
	AWSConfig             awsConfig
	AnalyticsIDFactory    func(ctx context.Context) string
	RedirectConfig        redirectConfig
	LiveApp               liveapp.Config
	AuthClient            *auth0.Client
	RemoteCache           *remotecache.Client
	AnalyticsClient       analyticsService
	BMMClient             bmmClient
	BackgroundWorkerTopic *pubsub.Topic
}

func (r *Resolver) GetQueries() *sqlc.Queries {
	return r.Queries
}

func (r *Resolver) GetLoaders() *loaders.BatchLoaders {
	return r.Loaders
}

func (r *Resolver) GetFilteredLoaders(ctx context.Context) *loaders.LoadersWithPermissions {
	return r.FilteredLoaders(ctx)
}

func (r *Resolver) GetPersonalizedLoaders(ctx context.Context) *loaders.PersonalizedLoaders {
	return r.PersonalizedLoaders(ctx)
}

// GetProfileLoaders returns ErrProfileNotSet when the request has no profile
func (r *Resolver) GetProfileLoaders(ctx context.Context) (*loaders.ProfileLoaders, error) {
	if ls := r.ProfileLoaders(ctx); ls != nil {
		return ls, nil
	}
	return nil, ErrProfileNotSet
}

func (r *Resolver) GetS3Client() *s3.Client {
	return r.S3Client
}

func (r *Resolver) GetFileSigner() *signing.CloudFrontSigner {
	return r.FileSigner
}

// GetStreamSigner returns the stream-proxy URL signer (used by the export).
func (r *Resolver) GetStreamSigner() *streamtoken.Signer {
	return r.StreamURLSigner
}

// pickStreamProvider picks the upstream CDN identity for this request's VOD
// stream URLs, carried as the JWT `provider` claim to the stream-proxy.
//
// The Unleash `cdn-provider` flag's variant decides: `ioriver` or `cloudfront`
// select that proxy identity explicitly; an absent flag or an unknown variant
// yields ProviderUnspecified, which the signer resolves to
// streamtoken.DefaultPrimaryProvider (ioriver).
func (r *Resolver) pickStreamProvider(ctx context.Context) streamtoken.Provider {
	return pickProviderFromFlag(ctx, unleash.StreamCDNProviderFlag)
}

// pickLiveProvider is the livestream counterpart of pickStreamProvider, driven
// by the `live-cdn-provider` flag so live can be routed independently of VOD.
func (r *Resolver) pickLiveProvider(ctx context.Context) streamtoken.Provider {
	return pickProviderFromFlag(ctx, unleash.LiveCDNProviderFlag)
}

func pickProviderFromFlag(ctx context.Context, flag string) streamtoken.Provider {
	ginCtx, _ := utils.GinCtx(ctx)
	if ginCtx == nil {
		return streamtoken.ProviderUnspecified
	}
	flags := utils.GetFeatureFlags(ginCtx)
	v, ok := flags.GetVariant(flag)
	// Reported either way: the flag being absent here is the control
	// observation Unleash needs to show anything but 100% adoption.
	unleash.ReportConsidered(ginCtx, flag, v, ok)
	if !ok {
		return streamtoken.ProviderUnspecified
	}
	switch v {
	case unleash.StreamCDNProxyIORiver:
		return streamtoken.ProviderIoriver
	case unleash.StreamCDNProxyCF:
		return streamtoken.ProviderCloudFront
	}
	return streamtoken.ProviderUnspecified
}

func (r *Resolver) GetCDNConfig() export.CDNConfig {
	return r.APIConfig
}

func (r *Resolver) GetDB() *sql.DB {
	return r.DB
}

func (r *Resolver) GetDatabase() *sql.DB {
	return r.DB
}

type awsConfig interface {
	GetTempStorageBucket() string
}

type apiConfig interface {
	GetVOD2Domain() string
	GetFilesCDNDomain() string
}

type redirectConfig interface {
	GetPrivateKey() *rsa.PrivateKey
}

// Errors
var (
	ErrItemNotFound  = common.ErrItemNotFound
	ErrProfileNotSet = common.ErrProfileNotSet
)

// requestLocks is keyed by cache key; it serializes the factory call for a given
// key. It is a sync.Map because fields like CalendarEntry.buffer resolve
// concurrently (gqlgen dispatches one goroutine per field), so multiple
// goroutines may get-or-create a lock for the same key at once.
var requestLocks sync.Map // map[string]*sync.Mutex
var requestCache = cache.New[string, any]()

type timedCacheEntry[t any] struct {
	Cached time.Time
	Entry  t
}

var truncateTime = time.Second * 1

func withCacheAndTimestamp[r any](ctx context.Context, key string, factory func(ctx context.Context) (r, error), expiry time.Duration, timestamp *string) (r, error) {
	ctx, span := otel.Tracer("cache").Start(ctx, "with-timestamp")
	defer span.End()
	ts, err := utils.TimestampFromString(timestamp)
	if err != nil {
		var result r
		return result, err
	}
	if ts != nil {
		now := time.Now()
		if ts.After(now) {
			ts = &now
		}
		truncated := ts.Truncate(truncateTime)
		ts = &truncated
	}

	var entry timedCacheEntry[r]
	if result, ok := requestCache.Get(key); ok {
		if entry, ok = result.(timedCacheEntry[r]); ok {
			if ts == nil || entry.Cached.Equal(*ts) || entry.Cached.After(*ts) {
				return entry.Entry, nil
			}
		}
	}

	lockAny, _ := requestLocks.LoadOrStore(key, &sync.Mutex{})
	lock := lockAny.(*sync.Mutex)
	lock.Lock()
	defer lock.Unlock()

	if result, ok := requestCache.Get(key); ok {
		if entry, ok = result.(timedCacheEntry[r]); ok {
			if ts == nil || entry.Cached.Equal(*ts) || entry.Cached.After(*ts) {
				return entry.Entry, nil
			}
		}
	}

	item, err := factory(ctx)
	if err != nil {
		return entry.Entry, err
	}
	entry = timedCacheEntry[r]{
		Cached: time.Now().Truncate(truncateTime),
		Entry:  item,
	}
	requestCache.Set(key, entry, cache.WithExpiration(expiry))

	return entry.Entry, nil
}

type itemLoaders[k comparable, t any] struct {
	Permissions *loaders.Loader[k, *common.Permissions[k]]
	Item        *loaders.Loader[k, *t]
}

// resolverFor returns a resolver for the specified item
func resolverFor[k comparable, t any, r any](ctx context.Context, ls *itemLoaders[k, t], id k, converter func(context.Context, *t) r) (res r, err error) {
	ctx, span := otel.Tracer("resolver").Start(ctx, "item")
	defer span.End()
	obj, err := ls.Item.Get(ctx, id)
	if err != nil {
		return res, err
	}
	if obj == nil {
		return res, merry.Wrap(ErrItemNotFound)
	}

	if t, ok := any(obj).(loaders.HasKey[k]); ok && ls.Permissions != nil {
		err = user.ValidateAccess(ctx, ls.Permissions, t.GetKey(), user.CheckConditions{
			FromDate: true,
		})
		if err != nil {
			return res, err
		}
	}

	return converter(ctx, obj), nil
}

// resolverForIntID returns a resolver for items with ints as keys
func resolverForIntID[t any, r any](ctx context.Context, loaders *itemLoaders[int, t], id string, converter func(context.Context, *t) r) (res r, err error) {
	intID, err := strconv.ParseInt(id, 10, 32)
	if err != nil {
		return res, err
	}

	return resolverFor(ctx, loaders, int(intID), converter)
}

func imageOrFallback(ctx context.Context, images common.Images, style *model.ImageStyle, fallbacks ...common.Images) *string {
	ginCtx, _ := utils.GinCtx(ctx)
	languages := user.GetLanguagesFromCtx(ginCtx)
	s := "default"
	if style != nil && style.IsValid() {
		s = style.String()
	}
	img := images.GetStrict(languages, s)
	if img == nil {
		for _, fb := range fallbacks {
			img = fb.GetStrict(languages, s)
			if img != nil {
				break
			}
		}
	}
	if img == nil && s != "default" {
		s = "default"
		img = images.GetStrict(languages, s)
	}
	if img == nil {
		for _, fb := range fallbacks {
			img = fb.GetStrict(languages, s)
			if img != nil {
				break
			}
		}
	}
	return img
}

func messageStyleFromString(styleString string) *model.MessageStyle {
	style := &model.MessageStyle{}
	switch styleString {
	case "error":
		style.Background = "#bf3b32"
		style.Text = "#ffffff"
		style.Border = "#8c2b24"
	case "info":
		style.Background = "#6EB0E6"
		style.Border = "#1f5770"
		style.Text = "#ffffff"
	case "warning":
		style.Border = "#ff9408"
		style.Background = "#633800"
		style.Text = "#ffffff"
	default:
		style.Background = "#133747"
		style.Border = "#1f5770"
		style.Text = "#ffffff"
	}
	return style
}

// messageVariantFromString falls back to info: the CMS dropdown only offers the three
// valid values, so anything else is an empty or stale column rather than a real variant.
func messageVariantFromString(styleString string) model.MessageStyleVariant {
	variant := model.MessageStyleVariant(styleString)
	if !variant.IsValid() {
		return model.MessageStyleVariantInfo
	}
	return variant
}

func resolveMessageSection(ctx context.Context, r *messageSectionResolver, s *common.Section) ([]*model.Message, error) {

	ginCtx, _ := utils.GinCtx(ctx)
	timestamp := ginCtx.GetString(timestampContextKey)
	var timestampPointer *string
	if timestamp != "" {
		timestampPointer = &timestamp
	}

	t, err := utils.TimestampFromString(timestampPointer)
	if err != nil {
		return nil, err
	}
	if t != nil {
		now := time.Now()
		if t.After(now) {
			t = &now
		}
		truncated := t.Truncate(truncateTime)
		t = &truncated
	}

	if t != nil {
		// This code should just clear the cached entry from loader
		// in case the specified timestamp is later than the stored.
		key := fmt.Sprintf("section:%d:message_group", s.ID)
		stored, success := memorycache.Get[*time.Time](key)
		if !success || stored.Before(t.Truncate(truncateTime)) {
			r.Loaders.MessageGroupLoader.Clear(ctx, int(s.MessageID.Int64))
			now := time.Now().Truncate(truncateTime)
			memorycache.Set(key, &now, cache.WithExpiration(time.Minute*5))
		}
	}

	group, err := r.Loaders.MessageGroupLoader.Get(ctx, int(s.MessageID.Int64))
	if err != nil {
		return nil, err
	}

	if group == nil || !group.Enabled {
		return nil, nil
	}

	languages := user.GetLanguagesFromCtx(ginCtx)

	return lo.Map(group.Messages, func(i common.Message, _ int) *model.Message {
		return &model.Message{
			Variant: messageVariantFromString(i.Style),
			Style:   messageStyleFromString(i.Style),
			Title:   i.Title.Get(languages),
			Content: i.Content.Get(languages),
		}
	}), nil
}

func getProfile(ctx context.Context) (*common.Profile, error) {
	ginCtx, err := utils.GinCtx(ctx)
	if err != nil {
		return nil, err
	}
	p := user.GetProfileFromCtx(ginCtx)
	if p == nil {
		return nil, ErrProfileNotSet
	}
	return p, nil
}

func getTask(ctx context.Context, resolver *Resolver, taskID string) (*common.Task, error) {
	uid, err := uuid.Parse(taskID)
	if err != nil {
		return nil, err
	}
	task, err := resolver.Loaders.StudyTaskLoader.Get(ctx, uid)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, ErrItemNotFound
	}
	return task, nil
}

func getEpisode(ctx context.Context, resolver *Resolver, episodeID string) (*common.Episode, error) {
	id, err := strconv.ParseInt(episodeID, 10, 64)
	if err != nil {
		return nil, err
	}
	episode, err := resolver.Loaders.EpisodeLoader.Get(ctx, int(id))
	if err != nil {
		return nil, err
	}
	if episode == nil {
		return nil, ErrItemNotFound
	}
	return episode, nil
}

func (r *Resolver) sendMessage(ctx context.Context, itemID uuid.UUID, message *string, metadata map[string]any) (string, error) {
	err := ratelimit.Endpoint(ctx, "messages:send:"+itemID.String(), 2, false)
	if err != nil {
		return "", err
	}
	id := utils.GenerateRandomSecureString(32)
	var str string
	if message != nil {
		str = *message
	}

	var md pqtype.NullRawMessage
	if metadata != nil {
		md.RawMessage, err = json.Encode(ctx, metadata)
		md.Valid = err == nil
	}

	insertParams := sqlc.UpsertMessageParams{
		ID:       id,
		Message:  str,
		ItemID:   itemID,
		Metadata: md,
	}

	gc, err := utils.GinCtx(ctx)
	if err != nil {
		log.L.Warn().Err(err).Msg("sendMessage is unable to get GinCtx")
	} else {
		usr := user.GetFromCtx(gc)
		if len(usr.ChurchIDs) > 0 {
			insertParams.OrgID = int32(usr.ChurchIDs[0])
		}
		insertParams.AgeGroup = usr.AgeGroup
	}

	err = r.Queries.UpsertMessage(ctx, insertParams)
	if err != nil {
		log.L.Error().Err(err).Msg("Failed to save string to database")
		return "", merry.New("Failed to generate unique ID")
	}
	return id, nil
}

func (r *Resolver) updateMessage(ctx context.Context, id string, message *string, metadata map[string]any) (string, error) {
	err := ratelimit.Endpoint(ctx, "messages:update", 100, false)
	if err != nil {
		return "", err
	}
	var str string
	if message != nil {
		str = *message
	}
	var md pqtype.NullRawMessage
	if metadata != nil {
		md.RawMessage, err = json.Encode(ctx, metadata)
		if err != nil {
			return "", merry.Wrap(err)
		}
		md.Valid = true
	}
	err = r.Queries.UpdateMessage(ctx, sqlc.UpdateMessageParams{
		ID:       id,
		Message:  str,
		Metadata: md,
	})
	if err != nil {
		return "", err
	}
	return id, err
}

func (r *Resolver) getUserInfo(ctx context.Context, userID string) (auth0.UserInfo, error) {
	return memorycache.GetOrSet(ctx, "userinfo:"+userID, func(ctx context.Context) (auth0.UserInfo, error) {
		ginCtx, _ := utils.GinCtx(ctx)
		info, err := r.AuthClient.GetUser(ctx, ginCtx.GetString(auth0.CtxUserID))
		if err != nil {
			return auth0.UserInfo{}, err
		}
		return info, nil
	}, cache.WithExpiration(time.Second*2))
}

func uuidItemLoader[T any, R any](
	ctx context.Context,
	loader *loaders.Loader[uuid.UUID, *T],
	converter func(context.Context, *T) *R,
	idString string) (*R, error) {
	return itemLoader(ctx, loader, converter, uuid.Parse, idString)
}

func itemLoader[K comparable, T any, R any](
	ctx context.Context,
	loader *loaders.Loader[K, *T],
	converter func(context.Context, *T) *R,
	idValidator func(i string) (K, error),
	idString string,
) (*R, error) {
	uid, err := idValidator(idString)
	if err != nil {
		return nil, err
	}
	i, err := loader.Get(ctx, uid)
	if err != nil {
		return nil, err
	}
	if i == nil {
		return nil, ErrItemNotFound
	}
	return converter(ctx, i), nil
}
