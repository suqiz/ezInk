# v1.3 upgrade

1. Confirm the current version, instance path, available disk space, and maintenance window. Retain the old program, configuration, and full backup.
2. Stop the service and create a full backup with the old program outside the instance. Verify its checksum and restore it to a new directory for testing. Restrict access and encrypt backups.
3. Run the new program on the independent copy. Opening a schema 4 database saves a database backup and migrates it to schema 5. Repeated starts should remain stable.
4. Check themes, post and page URLs, categories, original and derivative images, drafts, and revisions. Verify the old public release is readable before explicitly building render version 6 output.
5. Check login, save, preview, publish, RSS, sitemap, and `/healthz/ready`. Review proxy caching and public assets to ensure drafts remain private.
6. Arrange an authorized production switch. Back up again before switching and retain the matching old program and database. Check the service, public URLs, and admin interface afterward.

Older instances retain all RSS items and full text by default. Change the item limit or excerpt mode in site settings and publish the settings to apply them.
