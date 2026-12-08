package graph

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bcc-code/bcc-media-platform/backend/graph/admin/model"
	"github.com/bcc-code/bcc-media-platform/backend/log"
	"github.com/bcc-code/bcc-media-platform/backend/sqlc"
	"github.com/bcc-code/bcc-media-platform/backend/user"
	"github.com/google/uuid"
	"github.com/samber/lo"
	"gopkg.in/guregu/null.v4"
)

const maxBlockedUsersPageSize = 200

// actorLabel names who performed an action, for blocked_users.blocked_by.
func actorLabel(p *Principal) string {
	if p == nil {
		return "unknown"
	}
	switch {
	case p.email != "":
		return p.email
	case p.apiKeyName != "" && p.userHeader != "":
		return p.apiKeyName + " (" + p.userHeader + ")"
	case p.apiKeyName != "":
		return p.apiKeyName
	default:
		return string(p.authMethod)
	}
}

func (r *Resolver) findGdprUsers(ctx context.Context, query string) ([]*model.GdprUser, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return []*model.GdprUser{}, nil
	}
	ids, err := r.Queries.FindGdprUserIDs(ctx, query)
	if err != nil {
		return nil, err
	}
	out := make([]*model.GdprUser, 0, len(ids))
	for _, id := range ids {
		blocked, err := r.Queries.IsUserBlocked(ctx, user.IdentityHash(id))
		if err != nil {
			return nil, err
		}
		out = append(out, &model.GdprUser{ID: id, Blocked: blocked})
	}
	return out, nil
}

func (r *Resolver) isUserBlocked(ctx context.Context, id string) (bool, error) {
	return r.Queries.IsUserBlocked(ctx, user.IdentityHash(strings.TrimSpace(id)))
}

func (r *Resolver) listBlockedUsers(ctx context.Context, first, offset *int) (*model.BlockedUserResult, error) {
	rows, err := r.Queries.ListBlockedUsers(ctx, sqlc.ListBlockedUsersParams{
		Lim: int32(min(max(lo.FromPtrOr(first, 50), 0), maxBlockedUsersPageSize)),
		Off: int32(max(lo.FromPtrOr(offset, 0), 0)),
	})
	if err != nil {
		return nil, err
	}
	res := &model.BlockedUserResult{Items: make([]*model.BlockedUser, 0, len(rows))}
	for _, row := range rows {
		res.Total = int(row.Total)
		res.Items = append(res.Items, &model.BlockedUser{
			ID:        row.ID.String(),
			Note:      row.Note.Ptr(),
			BlockedBy: row.BlockedBy,
			BlockedAt: row.BlockedAt.Format(time.RFC3339),
		})
	}
	return res, nil
}

func (r *Resolver) scrubUser(ctx context.Context, id string, note *string) (*model.GdprScrubResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("id is required")
	}

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback() //nolint:errcheck
	q := r.Queries.WithTx(tx)

	err = q.InsertBlockedUser(ctx, sqlc.InsertBlockedUserParams{
		IdentityHash: user.IdentityHash(id),
		Note:         null.StringFromPtr(note),
		BlockedBy:    actorLabel(principalFromCtx(ctx)),
	})
	if err != nil {
		return nil, err
	}

	// Order matters: these tables block profile deletion (RESTRICT / NO ACTION) or have no FK at all.
	deletes := []func(context.Context, string) (int64, error){
		q.GdprDeleteCollectionEntries,
		q.GdprDeleteCollections,
		q.GdprDeleteDevices,
		q.GdprDeleteTaskAnswers,
		q.GdprDeleteProgress,
		q.GdprDeleteMediaProgress,
		q.GdprDeleteAchievements,
		q.GdprDeleteSurveyQuestionAnswers,
		q.GdprDeleteSubscriptions,
		q.GdprDeleteExports,
	}
	var deleted int64
	for _, del := range deletes {
		n, err := del(ctx, id)
		if err != nil {
			return nil, err
		}
		deleted += n
	}

	groupIDs, err := q.GdprDeleteProfiles(ctx, id)
	if err != nil {
		return nil, err
	}
	deleted += int64(len(groupIDs))

	n, err := q.GdprDeleteUser(ctx, id)
	if err != nil {
		return nil, err
	}
	deleted += n

	if err := tx.Commit(); err != nil {
		return nil, err
	}

	r.clearUserCaches(ctx, id, groupIDs)

	return &model.GdprScrubResult{DeletedRows: int(deleted), ProfilesDeleted: len(groupIDs)}, nil
}

// clearUserCaches drops cached personal data; enforcement doesn't depend on it.
func (r *Resolver) clearUserCaches(ctx context.Context, id string, groupIDs []uuid.UUID) {
	rc := r.AuthConfig.RemoteCache
	if rc == nil {
		return
	}
	keys := []string{"users:" + id}
	for _, g := range groupIDs {
		keys = append(keys, "profiles:"+g.String()+":"+id)
	}
	if err := rc.Client().Del(context.WithoutCancel(ctx), keys...).Err(); err != nil {
		log.L.Warn().Err(err).Msg("failed to clear caches for scrubbed user")
	}
}

func (r *Resolver) unblockUser(ctx context.Context, blockedUserID string) (bool, error) {
	id, err := uuid.Parse(blockedUserID)
	if err != nil {
		return false, fmt.Errorf("invalid id: %w", err)
	}
	n, err := r.Queries.DeleteBlockedUser(ctx, id)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}
