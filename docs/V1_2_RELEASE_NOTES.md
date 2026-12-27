# ezInk 1.2.0-rc.1

The Linux amd64 candidate embeds the admin interface, default theme, and database migrations. Node.js is not required at runtime.

This release introduced the Editorial default theme, archives, article tables of contents, and Article microdata. It improved admin pagination, draft recovery, revision comparison, and media management. Release pruning supports previews and protection. Snapshots and fingerprinted assets reduce repeated reads. The database moves to schema 4 and the renderer to version 5.

The release fixes backup restoration after deleting empty categories, interrupted publishing and pruning, and draft cleanup on sign-out. Embedded scripts and default styles support gzip. The page path `404` is reserved for system error pages. Rename any draft using that path.

Stop the instance and take a full backup with the old program before upgrading. Rehearse on an independent copy. See the [upgrade guide](V1_2_UPGRADE.md) and [rollback guide](V1_2_ROLLBACK.md).
