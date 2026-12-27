# v1.2 rollback

For a public content rollback, select a retained release in admin Releases. Switching the public release and its site settings preserves editing drafts.

For a program rollback, stop the new instance and back it up first. Use the old program to restore the pre-upgrade full backup into a new directory. Verify the old program and database together before an authorized service switch. The old program cannot open a schema 4 database. Preserve and migrate changes made after the backup separately.
