# Media library

## Search and organize

The admin Media page searches filenames, display names, descriptions, and post or page titles. Search uses a trimmed literal substring and ignores ASCII letter case. A current title finds images referenced by any saved revision, while an older title finds images from the corresponding revision. Image details list linked content and the title at the time of reference.

All, In use, and Unused counts follow the date, type, collection, and search filters. In use includes saved history, trash, and import associations. Unused means there are no such persistent references. Unsaved browser content is excluded. The server rechecks references and import associations before deletion.

Dates use the site time zone and come from upload records. Images without records show Unknown date and sort last by date. Size sorting uses the stored source byte count. Filter and pagination URLs can be bookmarked, and returning from details preserves list filters.

## Editor and collections

The image picker offers All images, This post or This page, Recent uploads, and collection filters. Recent uploads covers the last 30 days. This post extracts local images from the current Markdown, including unsaved changes, and deduplicates them in first-seen order. Alt text belongs to each image reference and can be edited separately.

An upload matching the original bytes offers Use existing, Upload a copy, or Cancel. Historical re-encoded sources do not participate in original-byte matching. Publishing is blocked while a choice is pending. Cancelling inserts no image. Without scripts, a duplicate upload can open existing details or be reselected as a copy.

Display name and Description in image details are private management fields. Manage collections creates, renames, and deletes flat collections. Images can belong to multiple collections. Selection applies to the current page only. Bulk actions add or remove collection membership. Deleting a collection preserves images.

The bulk dropdown selects the destination for adding images. Remove from this collection always removes membership from the collection currently being viewed and leaves content references unchanged. In Markdown mode, place the cursor inside image syntax to edit that image, or before or after it to insert another.

## Upgrade and rollback

Stop the instance and use the old program to make a full backup. Retain the old program and a complete instance copy. Start the new program on an independent copy. Migration 006 adds private metadata and source size; 007 adds collections and associations. A database snapshot is saved before migration.

Startup backfills unknown source sizes, checking source digests and committing each item. Restarting resumes incomplete items. If a source is missing or its digest differs, startup reports an error. Restore the source from a trusted backup and retry. Uploads also prompt for backup restoration when a matching original is missing or damaged and no usable copy exists.

Full backups include the new tables. New versions can restore and upgrade older backups. Markdown exports retain `site.json` and the `media` directory and add `media-library.json` with stable image IDs, private descriptions, and collection associations. Protect backups and exports as sensitive data.

To roll back, stop the new instance, restore the pre-upgrade full backup into a new directory, and verify it with the old program before switching. Never open an upgraded database with the old program. A database snapshot alone cannot ensure consistency with media and releases.
