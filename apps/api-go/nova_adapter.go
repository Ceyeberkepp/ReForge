package main

// Nova Engine adapter — the single place ReForge's web/API tier touches the
// shared Cyverax Nova core engine (@cyverax/nova-engine 0.2.0, native Go
// mirror vendored under internal/nova; see internal/nova/VENDOR.md).
// Nexus Workspace / NovaNexus is excluded from Nova Engine by the owner's
// direction and does not integrate this package.
//
// First hot path adopted: the dashboard inventory summary. It previously ran
// seven COUNT queries plus a full gold-image scan (DB + filesystem state +
// queue-image validation per image) on every dashboard request. Inventory
// counts change slowly, so they are cached for dashboardInventoryTTL;
// deployment queue counts stay fresh on every request because operators
// watch them move. The login throttle is deliberately NOT replaced: its
// account-keyed lockout semantics are stricter than a token bucket.

import (
	"time"

	"github.com/Ceyeberkepp/ReForge/apps/api-go/internal/nova"
)

const dashboardInventoryTTL = 5 * time.Second

var dashboardInventoryCache = nova.NewNovaCache[map[string]any](16, dashboardInventoryTTL.Milliseconds())

// dashboardInventory returns the cached inventory summary, recomputing it via
// load on a miss/expiry. The returned map is a copy; callers may add
// per-request fields without mutating the cached entry. Load errors are not
// cached.
func dashboardInventory(now time.Time, load func() (map[string]any, error)) (map[string]any, error) {
	if cached, ok := dashboardInventoryCache.Get("inventory", now.UnixMilli()); ok {
		return copyStringAny(cached), nil
	}
	fresh, err := load()
	if err != nil {
		return nil, err
	}
	dashboardInventoryCache.Set("inventory", copyStringAny(fresh), dashboardInventoryTTL.Milliseconds(), nil, now.UnixMilli())
	return fresh, nil
}

func copyStringAny(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// novaEngineStats reports real counters from the running engine cache for
// the health endpoint. No fabricated numbers.
func novaEngineStats() map[string]any {
	s := dashboardInventoryCache.Stats()
	return map[string]any{
		"name":    "@cyverax/nova-engine",
		"version": nova.Version,
		"native":  "go",
		"dashboardInventoryCache": map[string]any{
			"hits": s.Hits, "misses": s.Misses, "hitRate": s.HitRate,
			"evictions": s.Evictions, "expirations": s.Expirations,
			"size":  s.Size,
			"ttlMs": dashboardInventoryTTL.Milliseconds(),
		},
	}
}
