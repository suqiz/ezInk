# Operations and isolation

The admin interface and public site share one process. The application listens on loopback only. Production access requires a trusted HTTPS reverse proxy.

## Start and stop

Run `ezink serve --instance <directory>` in the foreground. Stop the corresponding process with Ctrl-C or SIGTERM. Verify the process command and instance path before stopping it. The service holds an instance lock. Stop it before offline builds, imports, or backups.

## Publishing and pruning

Publishing builds and verifies a complete directory before atomically switching `current`. On restart, the current manifest is used to recover the database release pointer. Releases in the admin interface can roll back to a retained version while preserving editing drafts.

Preview release counts and disk usage in Releases before confirming pruning. The current release, most recent rollback release, and manually protected releases are always retained. Stop pruning and investigate unknown files, symlinks, or damaged manifests. Startup recovery resumes marked deletions after an interruption. Make a full backup and protect releases needed for long-term retention before pruning.

Public media comes from the current release. Public assets already cached by browsers cannot be remotely revoked. Historical theme fingerprint assets remain accessible while their releases are retained.

## Upgrades

See the [upgrade guide](V1_3_UPGRADE.md), [rollback guide](V1_3_ROLLBACK.md), and [backup guide](BACKUP.md). Arrange an authorized maintenance window for service and proxy changes.

## Health checks

`/healthz` checks process liveness. `/healthz/ready` checks the current release and active database record. Both disable caching. A proxy can forward readiness to the loopback service and must disable caching for that path. These checks do not verify all site checksums. Release comparison, rollback confirmation, and on-demand storage statistics are available in Releases.
