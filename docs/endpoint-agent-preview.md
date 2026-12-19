# Endpoint agent preview

The native agent provides enrollment and inventory check-in only. It cannot run remote commands or write deployment images. This is a development preview, not a supported production installer.

## Transport requirements

The agent requires an HTTPS origin whose certificate is trusted by the host OS. It does not skip certificate validation or follow redirects.

For direct TLS termination at the API, no proxy setting is necessary. For the bundled Nginx reverse proxy, configure `REFORGE_AGENT_TRUSTED_PROXY_IPS` in the Compose environment file with the exact, stable IP address(es) of the immediate trusted reverse proxy on the private backend network. The API receives this setting through the Compose service environment. The default is empty, which rejects every forwarded HTTPS assertion. Configure a stable private proxy address in the deployment before enabling enrollment; container addresses allocated dynamically may change on recreation.

Do not publish the API port directly, trust an entire container subnet, or set the list to a client address. The proxy must terminate TLS, overwrite X-Forwarded-Proto rather than append to it, and restrict backend access. The bundled Nginx configuration overwrites the header. A forwarded header from an unlisted peer is rejected even if it says HTTPS. If the proxy address changes, inventory check-ins will fail closed until the configuration is corrected.

## Enrollment

A full administrator issues a short-lived, one-use enrollment token for an existing host. Run the agent with `REFORGE_SERVER` set to the trusted HTTPS origin and `REFORGE_ENROLLMENT_TOKEN` set to that token:

```text
reforge-agent enroll CONFIG_PATH
reforge-agent run CONFIG_PATH
```

Use a new configuration path in a private administrator-controlled directory. The token is consumed by enrollment; remove it from the process environment afterward. The resulting credential is host-scoped and revocable. On Linux, the file is created with mode 0600. On Windows, the entire configuration is encrypted with the native current-user Data Protection API (DPAPI). Run enrollment and the agent under the same Windows account; the configuration cannot be transferred to an unrelated user. Existing plaintext Windows preview configurations are rejected; revoke the old credential and enroll again using a new path. Windows still requires administrator-managed restrictive directory and file ACLs to prevent unauthorized replacement or deletion; automatic ACL enforcement and native service installation remain outstanding.

Check-in reports hostname, OS, architecture, CPU count and agent version. Successful inventory submission requires an explicit server acknowledgement. The default interval is 60 seconds; the client accepts server-supplied intervals from 30 to 300 seconds. Authentication failures stop the agent and require administrator review rather than retrying a revoked credential forever.

## Release gate

Verify native Windows and Linux builds, proxy trust, enrollment/revocation, private credential storage, and actual deployment with a trusted HTTPS certificate before enabling the agent in production.

## Install a Linux test endpoint

After the security workflow succeeds, download the `reforge-endpoint-ubuntu-latest` workflow artifact. Verify its provenance in the relevant GitHub Actions run and use the expected binary hash from `SHA256SUMS`. The installer does not download executable code or accept an unverified binary.

```bash
sudo bash install-linux.sh ./reforge-agent EXPECTED_SHA256
```

The installer prompts for a trusted HTTPS origin and the one-use enrollment token, creates a dedicated unprivileged service account, enrolls with private file permissions and registers a hardened systemd service. It does not overwrite an existing different agent binary or service definition. The enrollment token is not written into the unit or passed as a command-line argument. Check `systemctl status reforge-agent` and confirm the first check-in under Hosts (PXE) → Endpoint agents.

The Windows artifact is a native CLI executable with current-user DPAPI configuration protection. Windows service installation and restrictive ACL automation are not yet included. Do not deploy it as a production Windows service until those steps are verified.
