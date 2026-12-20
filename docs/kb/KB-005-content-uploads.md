# KB-005 — Upload Gold Images, ISOs, drivers, and applications

ReForge stores deployment files in persistent content storage rather than in SQL.

Default container path:

```text
/var/lib/reforge/content
```

Persistent Docker volume:

```text
reforge-content
```

## Supported types

### Gold Images
`.wim`, `.esd`, `.img`, `.gz`, `.zst`, `.zip`

### ISOs
`.iso`

### Driver Packs
`.zip`, `.cab`, `.7z`

### Applications
`.msi`, `.exe`, `.msix`, `.appx`, `.pkg`, `.zip`, `.ps1`, `.sh`

## Upload behavior

The browser shows upload progress. Nginx streams large requests to the API instead of buffering the whole file in the web container.

## Check storage

```bash
docker volume ls | grep reforge-content
df -h
```

## Troubleshooting

If an upload fails:

```bash
cd /opt/reforge
docker compose --env-file .env -f infra/docker-compose.yml logs --tail=100 web
docker compose --env-file .env -f infra/docker-compose.yml logs --tail=100 api
```

Confirm sufficient free disk space before retrying a large ISO/image.

## Resume after an interrupted browser upload

For new gold images, ISOs, drivers and software packages, keep the same selected file and metadata in the same browser tab and submit again after connectivity returns. The client reads the server-acknowledged offset and does not delete the resumable transfer after an ambiguous error. A completed owner-bound receipt allows retry after a lost finalization response without creating a second catalog row; the server retains the small receipt for up to seven days, releasing the temporary data link after publication. Refreshing the page, changing the selected file or signing out does not preserve the browser's in-memory session; use Pending uploads to explicitly reselect the original file. If a session expires, verify the catalog before starting another upload. Existing catalog file replacements now use the same resumable transfer path. The original file remains referenced until the new file is fully verified and published.

## Manage pending uploads

The Pending uploads panel on Gold Images, ISO Library, Drivers and Applications shows your own staged transfers, their acknowledged byte count and whether they are ready for finalization. Use Discard only when you no longer intend to resume that upload. Discard requires confirmation and removes only staging data; it does not delete a published catalog record or image. A busy transfer cannot be discarded while the server holds its write/finalization lock. The panel refreshes periodically. After a browser reload, choose Resume and select the original file with the same name and size. The browser verifies the SHA-256 digest of each already committed chunk against the server, transfers only the remaining bytes, then verifies the entire staged file before publication. A mismatch or concurrent modification is rejected instead of finalizing mixed data. The original catalog metadata is retained. Verification reads the staged bytes from disk and may take time on large images; HTTPS and browser Web Crypto are required. This verifies the reselected file against stored bytes, not unread bytes from a previous file. Always select the original file. If the upload already completed in another browser, refresh the catalog instead of creating a duplicate.

## Resumable file replacement

Select a replacement file in the existing Gold Images, ISO Library, Drivers or Applications record. The server snapshots that record's current file reference and only updates it if the reference still matches at finalization. If another replacement wins first, the stale upload fails instead of overwriting the new record. Prior file bytes are retained for existing references; a replacement does not silently delete them. Gold image generalization approval is reset because it belongs to the previous bytes. When replacing a gold image or application installer from the edit form, save other metadata separately after the file operation completes. As with new uploads, a staged replacement can be resumed by selecting its original file in Pending uploads. Validate a multi-gigabyte replacement and conflicting concurrent replacements in a real deployment before production acceptance.
