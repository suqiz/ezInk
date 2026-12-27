# Upgrade to v1.6.0

1. Stop the existing service. Use the existing program to create a full backup outside the instance. Verify and retain the backup, the old binary and a complete instance copy; backups contain private data.
2. Rehearse the upgrade in a separate directory. Start v1.6.0 on that copy and verify login, drafts, media, published pages, custom themes, backup and a new publication.
3. v1.6.0 keeps database schema 7 and uses public render version 8. Existing published snapshots are not changed by starting the program. A new publication is needed to publish the new default theme. Custom themes retain their own assets and templates.
4. Check available disk space before publishing or restoring. Copy-on-write snapshots are opportunistic; filesystems or kernels that cannot safely clone files use ordinary durable writes.
5. Switch an actual deployment only after the independent rehearsal and the operator's authorization. Keep the old program and backup until the upgrade is accepted.

Derived in-memory caches are disposable and are not required in a backup. See [performance and storage](V1_6_PERFORMANCE.md) and [rollback](V1_6_ROLLBACK.md).
