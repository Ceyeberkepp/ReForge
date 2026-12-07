# Installation entitlements

This is an optional, offline verification foundation, not mandatory licensing or copy prevention. It does not change the availability of any deployment feature. A full copy of the content volume can copy its installation ID; a modified application can bypass verification. Never claim that this prevents reverse engineering.

1. Open Settings → Installation protection as an administrator and obtain the persistent installation ID.
2. On an offline trusted owner machine, from tools/releaseguard, generate a **separate** keypair (not the release signing key):

```sh
go run . -action keygen -private-key /secure/entitlement-private.pem -public-key /secure/entitlement-public.pem
go run . -action entitlement-public-key -public-key /secure/entitlement-public.pem
```

Set the resulting public-key string as REFORGE_ENTITLEMENT_PUBLIC_KEY on the API (or in the Compose environment) and recreate the API container. Never deploy or commit the private key.

3. Issue a license for a specific installation using its ID and a chosen future expiration:

```sh
go run . -action issue-entitlement -private-key /secure/entitlement-private.pem -installation-id "$INSTALLATION_ID" -license-id "$LICENSE_ID" -expires "$EXPIRATION_RFC3339"
```

4. Paste the resulting token into Settings. Invalid tokens do not overwrite existing ones. Status is reverified against the configured issuer, time and installation ID on each status request.

Preserve the private .installation directory within the persistent content root during legitimate upgrades and disaster recovery. The ID is an identifier, not a secret or hardware fingerprint. Changing trust keys invalidates previous tokens. No online activation, duplicate-installation detection, revocation, or enforcement is implemented; those require an owner-controlled authority and explicit recovery/licensing policy.
