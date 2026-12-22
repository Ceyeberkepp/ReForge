# Nova Engine in ReForge

ReForge's web/API tier (`apps/api-go`) runs on the shared Cyverax Nova core
engine, `@cyverax/nova-engine@0.2.0`, via its native Go mirror vendored under
`apps/api-go/internal/nova/` (see `VENDOR.md` there for provenance/checksums).
All engine wiring goes through one adapter, `apps/api-go/nova_adapter.go`.
Nexus Workspace / NovaNexus is excluded from Nova Engine and does not
integrate it. The React web UI (`apps/web`) is unchanged.

## What is integrated

- **Dashboard inventory cache**: `GET /api/dashboard` previously ran seven
  COUNT queries plus a full gold-image scan (DB + filesystem state +
  queue-image validation per image) on every request. Inventory counts and
  gold-image ready/missing now come from Nova Engine's `NovaCache` with a 5s
  TTL; deployment queue counts stay fresh on every request. Load errors are
  never cached, and the cached map is copy-isolated from per-request fields.
- **Real stats**: `GET /health` includes `novaEngine` with the engine
  version and live cache counters (hits/misses/hitRate/evictions/
  expirations/size). No fabricated numbers.
- **Per-source-IP rate limiting**: Nova `RateLimiter` token buckets guard
  the unauthenticated surfaces — login (20 burst, 20/min sustained), agent
  enrollment (10 burst, 10/min), host registration (60 burst, 60/min) —
  keyed on the TCP peer address only, never `X-Forwarded-For`. Refusals are
  429 with a real `Retry-After`. This caps password spraying across
  usernames and Argon2 CPU exhaustion from one source, which the
  per-account lockout alone cannot. Behind a reverse proxy all clients
  share the proxy's bucket; capacities are sized above human/operator
  rates for that case. `GET /health` reports tracked-IP counts per limiter.
- **Deliberately not replaced**: the account-keyed login lockout
  (`login_throttle.go`, 5 failures → 15-minute lockout, live-verified over
  HTTP against PostgreSQL 2026-12-22) is stricter than the engine token
  bucket, so it stays and now also returns `Retry-After`. Engine adoption
  must be identical-or-stricter on security surfaces. Agent check-in,
  worker polling and PXE boot are deliberately not IP-limited: legitimate
  fleets share NAT/proxy addresses there.

## Verify

```sh
cd apps/api-go && go test ./... && go vet ./...
go test -run '^$' -bench DashboardInventoryCacheHit -benchtime 200000x .
```

Benchmark numbers from the integrating session are recorded in the PR;
re-run on target hardware. The cache-hit path replaces 7 COUNT queries + a
gold-image filesystem scan per dashboard poll within the 5s window.
