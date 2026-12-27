# Backup and restore

## Admin transfer

Use **Backup & Restore** in the sidebar on both running instances. Download the full backup on the source. On the destination, select the file, confirm replacement, then click **Restore from Backup**. Only import archives you trust. Check that you know the source administrator password first. The import replaces the account and clears sessions on the destination. New exports omit login sessions. The CLI and admin use the same archive format.

Save edits first. Browser-only recovery data, local backup folders and import work files are excluded. Exports and imports serialize admin writes. During restore, the server verifies and rebuilds in a temporary directory, then briefly pauses reads to switch sites. The destination keeps its own `config.toml`. A changed base URL triggers a new build for generated links. Manually entered absolute URLs and historical releases retain their original URLs.

Allow space for the upload, extracted files and rebuilt releases. Limits are 2 GiB of file data and 100,000 files. For large transfers, update reverse proxy body limits and timeouts for the two backup endpoints as shown in the [Nginx example](../examples/deployment/production/blog.example.org.conf). The application allows 30 minutes to upload and one hour total for transfer and processing.

The previous site remains under `backups/pre-restore-*/old` in the destination instance. Treat it as sensitive, including its sessions. To recover it, stop the service, run the CLI backup command on that directory, and restore the resulting archive to a new directory. Retain or remove the old copy according to your backup policy after checking the restored site. If interrupted during the switch, the next startup rolls back an uncommitted switch automatically.

## Offline commands

Stop the instance service first. Offline commands use the instance lock and report a busy instance if it is running. Use new output paths.

```bash
./ezink backup --instance .local/ezink --out .local/backup.tar.gz
./ezink restore .local/backup.tar.gz --into .local/restored
./ezink export markdown --instance .local/restored --out .local/markdown
```

Backups use a consistent SQLite snapshot and include configuration, private media, themes, releases, and a checksum manifest. Archives may contain password hashes, sessions, and drafts. They use mode 0600. Encrypt them and keep an independent copy. Original media may contain location metadata.

Restore requires a new directory. It checks paths, file types, sizes, and SHA-256, and rejects symlinks and duplicate paths. It clears sessions, checks the current release against database state, and rebuilds to verify public output. Checksums do not establish provenance. Restore only trusted backups.

Markdown exports include current content, revisions, media, and site metadata. Trash remains in the full backup. Protect exports as sensitive data.

## Upgrades and retention

The schema 4 migration saves a pre-migration database snapshot. Back up the entire instance with the old version before upgrading and retain the old program and instance. An older program cannot open an upgraded database.

Newer versions can restore trusted older archives. Across render versions, restoration verifies historical public snapshots and rebuilds output with the new renderer. Within the same render version, file checksums are compared. See the [v1.2 upgrade guide](V1_2_UPGRADE.md) and [v1.3 upgrade guide](V1_3_UPGRADE.md).

Release pruning permanently removes unprotected historical releases. Preview the operation and keep a full backup. The current release, most recent rollback release, and manually protected releases are retained.
