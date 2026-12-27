# v1.3 rollback

## Public release only

In admin Releases, select Review rollback and inspect changes to content, navigation, and settings. Confirm to switch. If the current release changes, review the impact again. Drafts and revision history are preserved. The target release directory is verified before rollback.

## Program and database

Stop the service and back up the complete upgraded instance. A schema 4 program cannot open a schema 5 database. Restore and verify the pre-upgrade backup in a new directory using the matching old program before an authorized switch. Retain the upgraded instance to reconcile later writes.

If content was added after upgrading, export Markdown and media and keep a full backup. Record revision and path differences. Restoring an old backup omits later published and draft changes. Merge and verify them on an independent copy before switching.

If restore fails, retain the original backup and failure record. Check checksums, disk space, and permissions. Do not serve the failed restore directory. Restore again from a verified backup into a new directory.
