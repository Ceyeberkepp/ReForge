# Remote image delivery preview

Disabled by default. Enable `REFORGE_REMOTE_IMAGE_ENABLED=true` only after HTTPS and private backend network validation. When using a reverse proxy, configure `REFORGE_REMOTE_IMAGE_TRUSTED_PROXY_IPS` with the exact stable IP addresses of the immediate TLS-terminating proxy. The default empty list rejects all forwarded TLS assertions. The proxy must overwrite, not append, X-Forwarded-Proto and the API must not be externally exposed. Direct TLS needs no allowlist.

A full administrator can issue a two-hour image download credential for an approved, waiting or running deployment. Treat the credential as sensitive; supply it as an Authorization bearer header, never in a URL. A client must verify the received image SHA-256 independently. Rotating or revoking a credential blocks subsequent requests; it does not interrupt a response already in flight. Range requests made after expiration or revocation are rejected.

This preview grants read-only access to one assigned, approved image. It does not attest a device, authorize disk writes, enroll agents or provide general worker access. Verify grant issuance, revocation, range downloads, multiple gigabyte transfers and trusted proxy configuration before enabling in a production environment.
