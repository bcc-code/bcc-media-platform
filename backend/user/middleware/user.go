package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"github.com/bcc-code/bcc-media-platform/backend/loaders"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	cache "github.com/Code-Hex/go-generics-cache"
	"github.com/ansel1/merry/v2"
	"github.com/bcc-code/bcc-media-platform/backend/auth0"
	"github.com/bcc-code/bcc-media-platform/backend/common"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/members"
	"github.com/bcc-code/bcc-media-platform/backend/remotecache"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/unleash"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/bcc-code/bcc-media-platform/backend/utils"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/samber/lo"
	"go.opentelemetry.io/otel"
)

const explicitRolesHeader = "x-explicit-roles"

var userCacheLocks = utils.SyncMap[string, *sync.Mutex]{}

var userCache = cache.New[string, *common.User]()
var rolesCache = cache.New[string, map[string][]string]()

func ageFromBirthDate(birthDate string) int {
	date, err := time.Parse(time.DateOnly, birthDate)
	if err != nil {
		return 0
	}
	now := time.Now()

	// years since birth
	years := now.Year() - date.Year()

	// if the user hasn't had their birthday yet this year, subtract a year
	if now.Month() < date.Month() || (now.Month() == date.Month() && now.Day() < date.Day()) {
		years--
	}

	return years
}

func getExplicitRolesFromContext(ctx *gin.Context, queries *sqlc.Queries) []string {
	var result []string
	if explicitRoles := ctx.GetHeader(explicitRolesHeader); explicitRoles != "" {
		allRoles, err := getRoles(ctx, queries)
		if err != nil {
			log.L.Error().Err(err).Msg("Loading roles for explicit-roles header failed")
		} else {
			specifiedRoles := strings.Split(explicitRoles, ",")

			for _, r := range specifiedRoles {
				if _, ok := allRoles["explicit:"+r]; ok {
					result = append(result, r)
				}
			}
		}
	}
	return result
}

func getFeatureFlagRolesFromContext(ctx *gin.Context, queries *sqlc.Queries) []string {
	var roles []string
	featureFlags := unleash.GetFeatureFlags(ctx)

	for _, flag := range featureFlags.List() {
		roles = append(roles, unleash.RolePrefix+flag)
	}

	if len(roles) > 0 {
		recordFlagRoleCandidates(ctx, queries, featureFlags)
	}

	return roles
}

// withRequestRoles returns u with the roles that belong to this request added.
//
// The roles from x-explicit-roles and the feature flag header vary per request,
// but the user they are attached to is cached — in Redis for five minutes and in
// process for one. Storing them on the cached user made a caller's effective
// roles depend on whichever request happened to populate the cache, and every
// other request for that user then inherited them.
//
// The cached *common.User is shared, so this copies rather than appending in
// place. Roles gets a fresh slice; the remaining fields are values or, in
// ChurchIDs' case, only ever read.
func withRequestRoles(u *common.User, requestRoles []string) *common.User {
	if u == nil || len(requestRoles) == 0 {
		return u
	}
	withRoles := *u
	withRoles.Roles = slices.Concat(u.Roles, requestRoles)
	return &withRoles
}

// recordFlagRoleCandidates notes which of the incoming flags could actually
// change a permission outcome through the role machinery.
//
// Every flag becomes a role, but a role only gates anything if a usergroup with
// that code exists — otherwise no content, page or application references it and
// the role is inert. getRoles already holds every usergroup code in a 60-minute
// cache, so narrowing to the flags that can matter costs no query.
//
// Only recorded here; counted later, if the request goes on to run a
// role-filtered query. A failure to load the roles means we cannot tell, so we
// record nothing rather than over-reporting.
func recordFlagRoleCandidates(ctx *gin.Context, queries *sqlc.Queries, featureFlags unleash.FeatureFlags) {
	allRoles, err := getRoles(ctx, queries)
	if err != nil {
		log.L.Warn().Err(err).Msg("Loading roles for feature-flag usage reporting failed")
		return
	}

	var candidates []unleash.FlagRef
	for _, flag := range featureFlags {
		// Both role shapes that FeatureFlags.List emits can be the gate.
		_, bare := allRoles[unleash.RolePrefix+flag.Key]
		_, withVariant := allRoles[unleash.RolePrefix+flag.Key+":"+flag.Variant]
		if bare || (flag.Variant != "" && withVariant) {
			candidates = append(candidates, unleash.FlagRef{Key: flag.Key, Variant: flag.Variant})
		}
	}

	unleash.SetRoleCandidates(ctx, candidates)
}

// NewUserMiddleware returns a gin middleware that ingests a populated User struct
// into the gin context
func NewUserMiddleware(queries *sqlc.Queries, remoteCache *remotecache.Client, ls *loaders.BatchLoaders, auth0Client *auth0.Client, blocklist *user.Blocklist) func(*gin.Context) {
	return func(ctx *gin.Context) {
		reqCtx, span := otel.Tracer("user/middleware").Start(ctx.Request.Context(), "run")
		defer span.End()

		// These come from headers on *this* request, so they must never be baked
		// into the cached user — see withRequestRoles.
		requestRoles := slices.Concat(
			getExplicitRolesFromContext(ctx, queries),
			getFeatureFlagRolesFromContext(ctx, queries),
		)

		authed := ctx.GetBool(auth0.CtxAuthenticated)

		// This can't be on the user object because that is cached for too long
		ctx.Set(user.CtxLanguages, user.GetAcceptedLanguagesFromCtx(ctx))

		// If the user is anonymous we just create a simple object and bail
		if !authed {
			span.AddEvent("Anonymous")
			ctx.Set(user.CtxUser,
				&common.User{
					Roles:     append(slices.Clone(requestRoles), user.RolePublic),
					Anonymous: true,
					ActiveBCC: false,
				})
			return
		}

		userID := ctx.GetString(auth0.CtxUserID)

		if blocklist.IsBlocked(userID, ctx.GetString(auth0.CtxPersonID)) {
			span.AddEvent("Blocked")
			ctx.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": "user_blocked", "message": "This account has been deleted"})
			return
		}

		if u, ok := userCache.Get(userID); ok {
			span.AddEvent("User From Cache")
			ctx.Set(user.CtxUser, withRequestRoles(u, requestRoles))
			return
		}

		getUserFromMembers := func(o *remotecache.Options) (*common.User, error) {
			o.SetTTL(time.Minute * 5)
			pid := ctx.GetString(auth0.CtxPersonID)
			intID, _ := strconv.ParseInt(pid, 10, 32)

			// Deliberately starts empty rather than from the request's roles: this
			// result is shared by every later request for this user, so only roles
			// derived from the user's own identity belong in it.
			var roles []string

			roles = append(roles, user.RoleRegistered)
			if ctx.GetBool(auth0.CtxIsBCCMember) {
				roles = append(roles, user.RoleBCCMember)
			} else {
				roles = append(roles, user.RoleNonBCCMember)
			}

			if pid == "" || pid == "0" {
				pid = ctx.GetString(auth0.CtxUserID)
			}

			u := &common.User{
				PersonID:  pid,
				Roles:     roles,
				Anonymous: false,
				ActiveBCC: ctx.GetBool(auth0.CtxIsBCCMember),
				AgeGroup:  "unknown",
				Gender:    "unknown",
			}

			saveUser := func() error {
				return queries.UpsertUser(ctx, sqlc.UpsertUserParams{
					ID:            u.PersonID,
					Roles:         u.Roles,
					DisplayName:   u.DisplayName,
					FirstName:     u.FirstName,
					ActiveBcc:     u.ActiveBCC,
					EmailVerified: u.EmailVerified,
					Email:         u.Email,
					AgeGroup:      u.AgeGroup,
					Age:           int32(u.Age),
					Gender:        u.Gender,
					ChurchIds: lo.Map(u.ChurchIDs, func(i int, _ int) int32 {
						return int32(i)
					}),
				})
			}

			//info, err := auth0Client.GetUserInfoForAuthHeader(ctx, ctx.GetHeader("Authorization"))
			//if err != nil {
			//	return nil, err
			//}
			//u.EmailVerified = info.EmailVerified
			u.EmailVerified = true

			if u.IsActiveBCC() {
				member, err := ls.MemberLoader.Get(ctx, int(intID))
				if err != nil || member == nil {
					marshalledU, _ := json.Marshal(u)
					log.L.Warn().
						Err(err).
						Int64("personId", intID).
						Str("user", string(marshalledU)).
						Msg("Failed to retrieve user from members.")

					span.AddEvent("User failed to load from members")

					dbUser, err := ls.UserLoader.Get(ctx, pid)
					if err != nil {
						log.L.Error().Err(err).Msg("Failed to retrieve user from database.")
					}
					if dbUser != nil {
						u = dbUser
					}

					// Caching and publishing to the request are the caller's job
					// below; doing it here would also skip the request roles.
					return u, nil
				}
				u.FirstName = member.FirstName

				// Update ActiveBCC based on actual affiliations from Members API
				u.ActiveBCC = members.HasActiveAffiliation(member.Affiliations)

				// Update roles if ActiveBCC status changed from initial Auth0 claim
				if u.ActiveBCC && !lo.Contains(roles, user.RoleBCCMember) {
					roles = append(roles, user.RoleBCCMember)
					roles = lo.Filter(roles, func(r string, _ int) bool {
						return r != user.RoleNonBCCMember && r != user.RolePublic
					})
				} else if !u.ActiveBCC && lo.Contains(roles, user.RoleBCCMember) {
					roles = lo.Filter(roles, func(r string, _ int) bool {
						return r != user.RoleBCCMember
					})
					roles = append(roles, user.RoleNonBCCMember)
				}

				switch member.Gender {
				case "Male":
					u.Gender = "male"
				case "Female":
					u.Gender = "female"
				default:
					u.Gender = "unknown"
				}
				u.Email = member.Email
				u.DisplayName = member.DisplayName

				u.Age = ageFromBirthDate(member.BirthDate)

				now := time.Now()
				affiliations := lo.Filter(member.Affiliations, func(i members.Affiliation, _ int) bool {
					return (i.ValidTo == nil || i.ValidTo.After(now)) && (i.ValidFrom == nil || i.ValidFrom.Before(now))
				})
				organizations, err := ls.OrganizationLoader.GetMany(ctx, lo.Map(affiliations, func(i members.Affiliation, _ int) uuid.UUID {
					return i.OrgUid
				}))
				if err != nil {
					log.L.Error().Err(err).Str("person_id", u.PersonID).Msg("Loading user organizations failed")
				}
				for _, org := range organizations {
					if org != nil && org.Type == "Church" {
						u.ChurchIDs = append(u.ChurchIDs, org.OrgID)
					}
				}
			} else {
				info, err := auth0Client.GetUser(ctx, ctx.GetString(auth0.CtxUserID))
				if err != nil {
					return nil, err
				}
				u.PersonID = info.UserId
				u.Email = info.Email
				u.DisplayName = info.Nickname
				u.EmailVerified = info.EmailVerified

				if by, ok := info.UserMetadata["birth_year"]; ok {
					year, err := strconv.ParseInt(by, 10, 64)
					if err == nil {
						u.Age = time.Now().Year() - int(year)
					}
				}
				u.CompletedRegistration = info.CompletedRegistration()
			}

			if u.Email == "" {
				// Explicit values make it easier to see that it was intended when debugging
				u.Email = "<MISSING>"
			}

			userRoles, err := GetRolesForEmail(reqCtx, queries, u.Email)
			if err != nil {
				err = merry.Wrap(err)
				log.L.Warn().Err(err).Str("email", u.Email).Msg("Unable to get roles")
			} else {
				roles = append(roles, userRoles...)
			}

			// Override ActiveBCC to true if user's email is in the bcc-members usergroup.
			// This allows database entries to override Members API results.
			if !u.ActiveBCC && lo.Contains(userRoles, user.RoleBCCMember) {
				u.ActiveBCC = true
				// Ensure bcc-members role is present
				if !lo.Contains(roles, user.RoleBCCMember) {
					roles = append(roles, user.RoleBCCMember)
				}
				// Remove non-bcc-members role
				roles = lo.Filter(roles, func(r string, _ int) bool {
					return r != user.RoleNonBCCMember
				})
			}

			ageGroupMin := 0
			for minAge, group := range user.AgeGroups {
				// Note: Maps are not iterated in a sorted order, so we have to find the lowest applicable range
				if u.Age >= minAge && minAge > ageGroupMin {
					u.AgeGroup = group
					ageGroupMin = minAge
				}
			}
			if u.AgeGroup != "" && u.IsActiveBCC() {
				roles = append(roles, "age-group:"+strings.ReplaceAll(u.AgeGroup, " ", ""))
			}

			u.Roles = roles

			err = saveUser()

			if err != nil {
				log.L.Error().Err(err).Str("person_id", u.PersonID).Msg("Saving user to database failed")
			}

			return u, nil
		}

		lock, _ := userCacheLocks.LoadOrStore(userID, &sync.Mutex{})
		lock.Lock()
		defer func() {
			lock.Unlock()
			userCacheLocks.Delete(userID)
		}()
		if u, err := remotecache.GetOrCreate[*common.User](ctx, remoteCache, fmt.Sprintf("users:%s", userID), getUserFromMembers); err == nil {
			span.AddEvent("User loaded into cache")
			userCache.Set(userID, u, cache.WithExpiration(60*time.Second))
			ctx.Set(user.CtxUser, withRequestRoles(u, requestRoles))
			return
		} else {
			log.L.Error().Err(err).Str("user_id", userID).Msg("Loading user from members API failed")
			ctx.Set(user.CtxUser, &common.User{
				Roles:     requestRoles,
				Anonymous: true,
				ActiveBCC: false,
			})
		}
	}
}

func getRoles(ctx context.Context, queries *sqlc.Queries) (map[string][]string, error) {
	ctx, span := otel.Tracer("user").Start(ctx, "getRoles")
	defer span.End()

	if roles, ok := rolesCache.Get(user.CacheRoles); ok {
		span.AddEvent("from cache")
		return roles, nil
	}

	allRoles := map[string][]string{}
	roles, err := queries.GetRoles(ctx)
	if err != nil {
		return nil, merry.Wrap(err)
	}

	lo.ForEach(roles, func(x sqlc.GetRolesRow, _ int) {
		if x.ExplicitlyAvailable {
			allRoles["explicit:"+x.Code] = x.Emails
		}
		allRoles[x.Code] = x.Emails
	})

	span.AddEvent("loaded into cache")
	rolesCache.Set(user.CacheRoles, allRoles, cache.WithExpiration(60*time.Minute))
	return allRoles, nil
}

// GetRolesForEmail returns all roles applicable for a specific email address.
// The roles are fetched from a local cache or if that is not available from the DB
func GetRolesForEmail(ctx context.Context, queries *sqlc.Queries, email string) ([]string, error) {
	ctx, span := otel.Tracer("user").Start(ctx, "GetRolesForEmail")
	defer span.End()
	var rtnRoles []string

	allRoles, err := getRoles(ctx, queries)
	if err != nil {
		return rtnRoles, merry.Wrap(err)
	}

	for k, emails := range allRoles {
		if lo.Contains(emails, email) {
			rtnRoles = append(rtnRoles, k)
		}
	}
	return rtnRoles, nil
}
