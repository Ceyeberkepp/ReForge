package main

// Nova Engine adapter — the single place ReForge's web/API tier touches the
// shared Cyverax Nova core engine (@cyverax/nova-engine 0.2.2, native Go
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
//
// Third hot path adopted: Nova RedactSecrets on every structured log
// line (slog ReplaceAttr in novaLogHandlerOptions, wired in main.go).
// Error attributes routinely carry URLs, enrollment tokens, and driver
// messages; secrets are scrubbed before they reach stdout/log shipping.
//
// Second hot path adopted: Nova RateLimiter as an additional per-source-IP
// token bucket on the unauthenticated credential/token surfaces (login,
// agent enrollment, host registration). The account lockout alone does not
// stop password spraying across many usernames or Argon2 CPU exhaustion
// from one source; the IP bucket caps that without weakening the lockout.
// Keys are the TCP peer address only (clientIP), never X-Forwarded-For, so
// a client cannot mint fresh buckets with a header. Behind a reverse proxy
// all clients share the proxy's bucket: capacities are sized for that
// (burst + sustained refill well above human/operator rates). Agent
// check-in, worker polling and PXE boot are deliberately NOT limited:
// legitimate fleets share NAT/proxy addresses there and must not be cut off.

import (
	"log/slog"
	"net/http"
	"strconv"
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

// Per-source-IP token buckets for unauthenticated surfaces. Bounded at
// 10,000 tracked IPs each. Since engine 0.2.2 eviction is fail-closed:
// only fully-refilled buckets may be evicted, so a fresh-IP flood cannot
// reset a victim IP's spent quota; new IPs are denied until a bucket
// fully refills.
var (
	// 20 burst, then 20/min sustained: far above human logins from one
	// NAT/proxy, far below an Argon2 password-spraying rate.
	loginIPLimiter = nova.NewRateLimiterWithMaxKeys(20, 20.0/60, 10000)
	// Enrollment is a rare operator action: 10 burst, 10/min sustained.
	enrollIPLimiter = nova.NewRateLimiterWithMaxKeys(10, 10.0/60, 10000)
	// Host registration happens in imaging boot storms: 60 burst, 60/min
	// sustained per source, still capping unauthenticated row creation.
	registerIPLimiter = nova.NewRateLimiterWithMaxKeys(60, 1, 10000)
)

// allowUnauth consumes one token from limiter for the request's source IP.
// On refusal it writes 429 with a real Retry-After (seconds, ceil, min 1;
// the engine's estimate is conservative because it does not credit refill
// elapsed since the bucket was last touched) and returns false.
func allowUnauth(w http.ResponseWriter, r *http.Request, limiter *nova.RateLimiter, detail string) bool {
	key := clientIP(r)
	if limiter.Allow(key) {
		return true
	}
	retrySec := (limiter.RetryAfterMs(key, 1) + 999) / 1000
	if retrySec < 1 {
		retrySec = 1
	}
	w.Header().Set("Retry-After", strconv.FormatInt(retrySec, 10))
	writeJSON(w, http.StatusTooManyRequests, map[string]string{"detail": detail})
	return false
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
		"rateLimiters": map[string]any{
			"loginTrackedIPs":    loginIPLimiter.Size(),
			"enrollTrackedIPs":   enrollIPLimiter.Size(),
			"registerTrackedIPs": registerIPLimiter.Size(),
		},
	}
}

// novaLogHandlerOptions redacts secrets from every string log attribute
// (including "error" values) via the Nova Engine redactor before the
// JSON handler writes it. Non-string attributes pass through untouched.
func novaLogHandlerOptions() *slog.HandlerOptions {
	return &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Value.Kind() == slog.KindString {
				a.Value = slog.StringValue(nova.RedactSecrets(a.Value.String()))
			}
			return a
		},
	}
}
