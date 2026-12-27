# Rollback from v1.6.0

For a public-site rollback only, use Releases to review and switch to a verified previous snapshot. Drafts and revisions remain in place. Historical releases remain independently readable; removal of a different release does not remove their files.

For a program rollback, stop the service and first preserve a full backup of the upgraded instance. Restore the pre-upgrade backup into a separate directory with the matching previous program, then verify it before any authorized switch. Restoring an older backup does not contain subsequent drafts or publication changes: preserve and reconcile those separately. Although v1.6.0 does not increase the database schema, direct downgrade of a live upgraded instance is not a substitute for this rehearsal; render version and derived release metadata have changed. Keep both backups and the upgraded instance until reconciliation is complete.
