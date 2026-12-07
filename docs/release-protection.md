# ReForge release protection

ReForge ships minified production browser assets without debugging source maps.
The production build rejects source/debug/key artifacts and Nginx refuses
requests for those file extensions. Native Go release binaries are compiled
without debug symbols or source path metadata (standard compiler flags).
These measures reduce accidental source exposure, not the ability to inspect
or reproduce intentionally distributed code.

## Signed distributions

The standalone dependency-free releaseguard tool uses Ed25519 to sign the
exact release manifest. SHA-256 digests identify every file, and verification
rejects modified, removed, extra or symlinked artifacts and an unexpected
version. Keep the staging directory immutable during signing and verification.

From tools/releaseguard, create a keypair **outside** the repository and outside
the release directory:

    go run . -action keygen -private-key /secure/reforge-private.pem -public-key /secure/reforge-public.pem

Only the release owner should control the private key. Never commit or ship it.
Distribute the public-key fingerprint through an independent trusted channel.
To sign and verify a staged release:

    go run . -action sign -root /tmp/reforge-release -version v1 -private-key /secure/reforge-private.pem
    go run . -action verify -root /tmp/reforge-release -version v1 -public-key /secure/reforge-public.pem

Use a trusted releaseguard executable built separately; a verifier provided by
an untrusted download is not itself a trust anchor. Verification is a pre-install
check, not runtime license enforcement.

The manual protected-release workflow packages the Go API, worker, node and
web production assets, then signs and verifies them. It requires an owner
configured repository secret REFORGE_RELEASE_PRIVATE_KEY_PEM and repository
variable REFORGE_RELEASE_PUBLIC_KEY_PEM. No key is generated or published by
the workflow. This is a signed binary bundle, not yet a replacement for the
existing source-based Docker installer.

## Limits

A public source repository can be cloned directly, and any software running
on a customer-controlled system can be examined or modified. Code signing
establishes provenance, not exclusivity or copy prevention. Keep proprietary
source private if that is the chosen distribution model, and replace the
public source-based installer with signed binaries before changing visibility.
Do not conceal behavior from endpoint security products or interfere with
legitimate diagnostics. Future license enforcement requires its own
installation identity and server-side entitlement validation.
