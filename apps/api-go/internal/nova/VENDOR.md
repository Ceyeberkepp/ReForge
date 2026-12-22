# Vendored: Nova Engine native Go module 0.2.2

- Pin: Ceyeberkepp/NovaEngine `7744e91769f89e737a8f464dd4a1e41ad4711fa9`
  (`@cyverax/nova-engine@0.2.2`, tag v0.2.2)
- Vendored contents: `native/go/nova.go`, `native/go/redact.go`,
  `native/go/nova_test.go` (verbatim), plus the engine `LICENSE`.
  sha256: nova.go `0d6ef5907cf550647d35bfa01c91ceab4038faae02e2388954ce90bfcd64a18e`,
  redact.go `8afff226707b3f8e9c9923e31fcc2e2636165d114094512b0ec8fd70816cc114`,
  nova_test.go `6e86c2968bf81c5157aece53e6800a0a22a6549b5bda2d0a6363d0f67c818ee2`.
- Why vendored: ReForge's API tier is Go; the native Go mirror runs in-process
  with zero dependencies, so the installer stays self-contained (no registry,
  no extra runtime). All host wiring goes through `apps/api-go/nova_adapter.go`.
- 0.2.2 change that matters here: rate-limiter eviction is fail-closed —
  only fully-refilled buckets may be evicted, so a fresh-key (fresh-IP)
  flood cannot flush a victim IP's spent login/enroll/register quota back
  to full; new IPs are denied until a bucket fully refills. Trade-off:
  under a sustained flood legitimate new IPs wait; buckets are sized
  10,000 tracked IPs each for the real population.
- License: proprietary, not open source (see `LICENSE`), vendored under the
  owner's explicit public/proprietary decision (Gustavo, 2026-12-21).
- Scope: Nexus Workspace / NovaNexus is excluded from Nova Engine by the
  owner's direction and must not integrate this package.
- Update procedure: replace the three `.go` files + `LICENSE` from the new
  pinned NovaEngine tag, update pin + sha256 above, run
  `go test ./...` in `apps/api-go`.
