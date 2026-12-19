package relay

import (
	"context"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"sync"
	"time"
)

// Entries are shared between lookup keys. Keep the longest configured TTL,
// then compare the original pointer so a concurrent refresh survives the scan.
func CleanupRoutes(ctx context.Context, now time.Time) error {
	groups, err := op.GroupList(ctx)
	if err != nil {
		return err
	}
	ttl := minResponsesAffinityTTL
	for _, g := range groups {
		ttl = max(ttl, responsesAffinityTTL(g))
	}
	for _, store := range []*sync.Map{&conversationAffinityStore, &responsesAffinityStore} {
		store.Range(func(k, v any) bool {
			if route, ok := v.(*affinityRoute); ok && route != nil && now.Sub(route.Timestamp) > ttl {
				store.CompareAndDelete(k, v)
			}
			return ctx.Err() == nil
		})
	}
	return db.GetDB().WithContext(ctx).Where("expires_at <= ?", now.Unix()).Delete(&model.ResponseBinding{}).Error
}
