package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/bcc-code/bcc-media-platform/backend/loaders"

	"cloud.google.com/go/pubsub"
	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler"
	gqlextension "github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/ansel1/merry/v2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/bcc-code/bcc-media-platform/backend/analytics"
	"github.com/bcc-code/bcc-media-platform/backend/auth0"
	"github.com/bcc-code/bcc-media-platform/backend/directus"
	"github.com/bcc-code/bcc-media-platform/backend/email"
	graphadmin "github.com/bcc-code/bcc-media-platform/backend/graph/admin"
	graphadmingenerated "github.com/bcc-code/bcc-media-platform/backend/graph/admin/generated"
	graphapi "github.com/bcc-code/bcc-media-platform/backend/graph/api"
	graphapigenerated "github.com/bcc-code/bcc-media-platform/backend/graph/api/generated"
	graphapimodel "github.com/bcc-code/bcc-media-platform/backend/graph/api/model"
	apiextension "github.com/bcc-code/bcc-media-platform/backend/graph/extension"
	"github.com/bcc-code/bcc-media-platform/backend/graph/gqltracer"
	graphpublic "github.com/bcc-code/bcc-media-platform/backend/graph/public"
	graphpublicgenerated "github.com/bcc-code/bcc-media-platform/backend/graph/public/generated"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/remotecache"
	"github.com/bcc-code/bcc-media-platform/backend/search"
	"github.com/bcc-code/bcc-media-platform/backend/signing"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/streamtoken"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/bcc-code/bmm-sdk-golang"
	"github.com/gin-gonic/gin"
	pkgerrors "github.com/pkg/errors"
	"github.com/vektah/gqlparser/v2/gqlerror"
	"strconv"
)

// Defining the Graphql handler
func graphqlHandler(
	db *sql.DB,
	queries *sqlc.Queries,
	loaders *loaders.BatchLoaders,
	searchService *search.Service,
	emailService *email.Service,
	fileSigner *signing.CloudFrontSigner,
	fileOrigins map[string]graphapimodel.FileOrigin,
	streamSigner *streamtoken.Signer,
	config envConfig,
	s3client *s3.Client,
	analyticsSalt string,
	authClient *auth0.Client,
	remoteCache *remotecache.Client,
	analyticsClient *analytics.Service,
	bmmClient *bmm.APIClient,
	jobPubSubTopic *pubsub.Topic,
) gin.HandlerFunc {
	resolver := graphapi.Resolver{
		DB:                    db,
		Queries:               queries,
		Loaders:               loaders,
		FilteredLoaders:       filteredLoaderFactory(queries),
		ProfileLoaders:        profileLoaderFactory(queries),
		PersonalizedLoaders:   personalizedLoaderFactory(queries),
		SearchService:         searchService,
		EmailService:          emailService,
		FileSigner:            fileSigner,
		FileOrigins:           fileOrigins,
		StreamURLSigner:       streamSigner,
		S3Client:              s3client,
		APIConfig:             config.CDNConfig,
		AWSConfig:             config.AWS,
		RedirectConfig:        config.Redirect,
		LiveApp:               config.LiveApp,
		AuthClient:            authClient,
		RemoteCache:           remoteCache,
		AnalyticsClient:       analyticsClient,
		BMMClient:             bmmClient,
		BackgroundWorkerTopic: jobPubSubTopic,
		AnalyticsIDFactory: func(ctx context.Context) string {
			ginCtx, err := utils.GinCtx(ctx)
			p := user.GetProfileFromCtx(ginCtx)
			if err != nil || p == nil {
				return "anonymous"
			}
			u := user.GetFromCtx(ginCtx)

			aID := analytics.GenerateID(p.ID, analyticsSalt)
			if u.IsActiveBCC() {
				return aID
			}
			return "ext-" + aID
		},
	}

	tracer := &gqltracer.GraphTracer{}

	// NewExecutableSchema and Config are in the generated.go file
	// Resolver is in the resolver.go file
	h := handler.NewDefaultServer(graphapigenerated.NewExecutableSchema(graphapigenerated.Config{Resolvers: &resolver}))
	h.Use(tracer)
	h.Use(gqlextension.FixedComplexityLimit(1000))
	h.Use(apiextension.DepthLimit{Max: 15})

	h.SetRecoverFunc(func(ctx context.Context, err interface{}) error {
		// Wrap the panic error with a stack trace using pkg/errors
		stackerr := pkgerrors.Errorf("panic recovered: %v", err)
		log.L.Error().
			Stack().
			Err(stackerr).
			Msg("A panic occurred during GraphQL resolve")

		return fmt.Errorf("Internal Server Error")
	})

	h.SetErrorPresenter(func(ctx context.Context, err error) *gqlerror.Error {
		gqlError := graphql.DefaultErrorPresenter(ctx, err)
		if code := merry.Value(err, "code"); code != nil {
			if gqlError.Extensions == nil {
				gqlError.Extensions = map[string]any{}
			}
			gqlError.Extensions["code"] = code
		}
		if userMessage := merry.UserMessage(err); userMessage != "" {
			log.L.Warn().Err(gqlError).Msg("GraphQL exception: " + userMessage)
			gqlError.Message = userMessage
		} else {
			if _, ok := err.(*gqlerror.Error); ok {
				return gqlError
			}
			ev := log.L.Error().Err(err).Str("path", gqlError.Path.String())
			if graphql.HasOperationContext(ctx) {
				ev = ev.Str("operation", graphql.GetOperationContext(ctx).OperationName)
			}
			ev.Msg("GraphQL resolver error")
			gqlError.Message = "error occurred"
		}
		return gqlError
	})

	return func(c *gin.Context) {
		h.ServeHTTP(c.Writer, c.Request)
	}
}

func publicGraphqlHandler(loaders *loaders.BatchLoaders) gin.HandlerFunc {
	resolver := graphpublic.Resolver{
		Loaders: &graphpublic.Loaders{
			EpisodeLoader: loaders.EpisodeLoader,
			SeasonLoader:  loaders.SeasonLoader,
			ShowLoader:    loaders.ShowLoader,
		},
	}

	tracer := &gqltracer.GraphTracer{}

	// NewExecutableSchema and Config are in the generated.go file
	// Resolver is in the resolver.go file
	h := handler.NewDefaultServer(graphpublicgenerated.NewExecutableSchema(graphpublicgenerated.Config{Resolvers: &resolver}))
	h.Use(tracer)
	h.Use(gqlextension.FixedComplexityLimit(500))
	h.Use(apiextension.DepthLimit{Max: 10})

	return func(c *gin.Context) {
		h.ServeHTTP(c.Writer, c.Request)
	}
}

func adminGraphqlHandler(config envConfig, db *sql.DB, queries *sqlc.Queries, loaders *loaders.BatchLoaders, directusClient *directus.Client, remoteCache *remotecache.Client, searchService *search.Service) gin.HandlerFunc {
	directusSecret := config.Secrets.Directus

	if directusSecret == "" && config.Admin.JWTSecret == "" {
		log.L.Debug().Msg("No Directus secret or admin JWT secret found in environment. Disabling endpoint")
		return func(c *gin.Context) {
			c.AbortWithStatus(404)
		}
	}

	resolver := graphadmin.Resolver{
		DB:      db,
		Queries: queries,
		Loaders: loaders,
		AuthConfig: graphadmin.AuthConfig{
			Directus:     directusClient,
			JWTSecret:    []byte(config.Admin.JWTSecret),
			DirectusURL:  config.Admin.DirectusURL,
			SecureCookie: config.Admin.SecureCookie,
			RemoteCache:  remoteCache,
		},
		SearchService: searchService,
		WebAppURL:     config.Admin.WebAppURL,
	}

	// NewExecutableSchema and Config are in the generated.go file
	// Resolver is in the resolver.go file
	h := handler.NewDefaultServer(graphadmingenerated.NewExecutableSchema(graphadmingenerated.Config{
		Resolvers: &resolver,
		Directives: graphadmingenerated.DirectiveRoot{
			Access:    graphadmin.AccessDirective,
			Superuser: graphadmin.SuperuserDirective,
			Audit:     resolver.AuditDirective,
		},
	}))
	h.Use(gqlextension.FixedComplexityLimit(5000))
	h.Use(apiextension.DepthLimit{Max: 20})
	// Per-operation authentication: the Directus secret or a DB API key as
	// x-api-key, or a token this service minted (admin-web); only the `auth`
	// mutations execute without credentials. @access enforces permissions.
	h.Use(graphadmin.AuthExtension{
		Queries:        queries,
		JWTSecret:      []byte(config.Admin.JWTSecret),
		DirectusSecret: directusSecret,
	})

	return func(c *gin.Context) {
		h.ServeHTTP(c.Writer, c.Request)
	}
}

func topbarSearchHandler(searchService *search.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		term := c.Param("term")
		if term == "" {
			c.JSON(400, gin.H{"error": "Search term is required"})
			return
		}

		sizeStr := c.DefaultQuery("size", "20")
		size := 20
		if s, err := strconv.Atoi(sizeStr); err == nil && s > 0 {
			size = s
			if size > 50 {
				size = 50
			}
		}

		results, err := searchService.TopbarSearch(c, term, size)
		if err != nil {
			log.L.Error().Err(err).Str("term", term).Msg("Topbar search failed")
			c.JSON(500, gin.H{"error": "Search failed"})
			return
		}

		c.JSON(200, results)
	}
}
