# Vendored: Nova Engine native Go module 0.2.0

- Pin: Ceyeberkepp/NovaEngine `b72f728` (`@cyverax/nova-engine@0.2.0`, tag v0.2.0)
- Vendored contents: `native/go/nova.go`, `native/go/redact.go`,
  `native/go/nova_test.go` (verbatim), plus the engine `LICENSE`.
  sha256: nova.go `94b259e9651a5764c51e58e9928b61682bcf11a07f6a41c3ef16a8cc6892e97d`,
  redact.go `8afff226707b3f8e9c9923e31fcc2e2636165d114094512b0ec8fd70816cc114`,
  nova_test.go `b31c4aa0f7fb62148cab0938735456cf4a9d536875e7b50767a1007448dc4db8`.
- Why vendored: ReForge's API tier is Go; the native Go mirror runs in-process
  with zero dependencies, so the installer stays self-contained (no registry,
  no extra runtime). All host wiring goes through `apps/api-go/nova_adapter.go`.
- License: proprietary, not open source (see `LICENSE`), vendored under the
  owner's explicit public/proprietary decision (Gustavo, 2026-12-21).
- Scope: Nexus Workspace / NovaNexus is excluded from Nova Engine by the
  owner's direction and must not integrate this package.
- Update procedure: replace the three `.go` files + `LICENSE` from the new
  pinned NovaEngine tag, update pin + sha256 above, run
  `go test ./...` in `apps/api-go`.
