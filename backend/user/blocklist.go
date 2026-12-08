package user

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/bcc-code/bcc-media-platform/backend/log"
)

// IdentityHash must match encode(sha256(convert_to(id, 'UTF8')), 'hex') used in the SQL guards.
func IdentityHash(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])
}

type blockedHashLister interface {
	ListBlockedUserHashes(ctx context.Context) ([]string, error)
}

// Blocklist is an in-memory copy of users.blocked_users, refreshed periodically.
type Blocklist struct {
	queries blockedHashLister
	mu      sync.RWMutex
	hashes  map[string]struct{}
}

func NewBlocklist(queries blockedHashLister) *Blocklist {
	return &Blocklist{queries: queries, hashes: map[string]struct{}{}}
}

func (b *Blocklist) Refresh(ctx context.Context) error {
	rows, err := b.queries.ListBlockedUserHashes(ctx)
	if err != nil {
		return err
	}
	hashes := make(map[string]struct{}, len(rows))
	for _, h := range rows {
		hashes[h] = struct{}{}
	}
	b.mu.Lock()
	b.hashes = hashes
	b.mu.Unlock()
	return nil
}

// Start loads the list once and keeps refreshing it until ctx is done.
func (b *Blocklist) Start(ctx context.Context, interval time.Duration) {
	if err := b.Refresh(ctx); err != nil {
		log.L.Error().Err(err).Msg("failed to load user blocklist")
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := b.Refresh(ctx); err != nil {
					log.L.Error().Err(err).Msg("failed to refresh user blocklist")
				}
			}
		}
	}()
}

func (b *Blocklist) IsBlocked(ids ...string) bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, ok := b.hashes[IdentityHash(id)]; ok {
			return true
		}
	}
	return false
}
