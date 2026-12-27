# v1.2 upgrade and rollback

Use these steps during an authorized maintenance window. Choose paths and service names appropriate to the environment.

## Before upgrading

1. Verify the candidate checksum, version, and architecture. Record the existing program version, configuration, instance location, and current release.
2. Stop the service and confirm the instance lock is released. Make a full backup with the old program outside the instance. Verify it and retain an independent copy.
3. Keep the old program and original instance. Restore the backup into a new directory or make a complete copy while stopped. Preserve symlinks and private permissions.
4. Run the new program on the copy. The first open migrates to schema 4 and saves a pre-migration database snapshot in `backups/`. This snapshot does not replace a full backup.
5. Test the copy on an isolated loopback port. If changing the address, update both addr and base_url in config.toml. Verify login, historical drafts, original downloads, URLs, themes, and restore.
6. Run media-backfill and build on the copy. Check the home page, posts, archives, RSS, sitemap, theme assets, release version, and disk space.
7. After verification and deployment authorization, arrange the service switch. Retain the old program, instance, and proxy configuration. Check health, public pages, and admin access. The proxy must pass the configured Host and overwrite client address headers for HTTPS production mode.

## Example commands

Use separate paths. Stop the relevant service before backup, restore, build, or media backfill.

```bash
sha256sum -c SHA256SUMS
OLD=/path/to/old/ezink
NEW=/path/to/candidate/ezink-linux-amd64
"$OLD" backup --instance /path/to/stopped-instance --out /private/new-backup.tar.gz
"$NEW" restore /private/new-backup.tar.gz --into /private/new-instance
"$NEW" media-backfill --instance /private/new-instance
"$NEW" build --instance /private/new-instance
"$NEW" backup --instance /private/new-instance --out /private/new-version-backup.tar.gz
"$NEW" restore /private/new-version-backup.tar.gz --into /private/restore-check
```

All outputs must be new paths. Encrypt and restrict access to backups, which may contain accounts, sessions, drafts, and original media. Restore clears sessions.

## Public release rollback

Select a verified historical release in Releases. Rollback atomically switches the public release and site settings while preserving drafts. Check pages, media, and the current version afterward. A newer retained release can also be selected. Protect releases before pruning.

## Program and database rollback

1. Stop the new instance and back it up to preserve subsequent writes.
2. Restore the pre-upgrade backup with the matching old program into a new directory. Verify data, URLs, and login.
3. Have an authorized maintainer switch the service to the matching old program and instance. Check the service and proxy. Keep the new instance for investigation or manual migration.

The old program cannot open an upgraded database. Restoring an old backup omits later changes, which must be preserved before switching. Replacing the executable alone cannot roll back the database.
