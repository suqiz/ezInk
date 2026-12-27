# Changelog

## 1.6.0

- Refine public reading and make homepage article typography consistent. Clarify editor previews, publication feedback and writing statistics.
- Batch publication reads and reuse eligible Markdown and unchanged rendered pages. Keep an independent full-render path for restore verification.
- Reuse unchanged release file blocks with Linux copy-on-write clones when supported, with durable writes as a fallback. Release size estimates are logical sizes.
- Keep database schema 7 and update public render version to 8. Back up and rehearse before upgrading; see the v1.6 guides.

## 1.5.1

- Configure homepage pagination independently of RSS and category archives. Existing sites default to ten posts per page.

## 1.5.0

- Browse published pages with draft settings in a private theme preview.
- Upload an optional title logo and browser icon. Refresh the ezInk mark.
- Save and publish settings in one action and clarify the RSS limit.
- Rebuild public pages to use render version 7. The database schema remains 7.

## 1.4.0

- Added media title search, combined filters, multiple collections, and editor access to images in the current content and recent uploads.
- Added duplicate-original prompts, private display names and descriptions, and a separate media organization export.
- Updated the database to schema 7. The public render version remains 6.
- Take a full backup with the previous version before upgrading. See the [media library upgrade guide](docs/MEDIA_LIBRARY.md).

## 1.3.0-rc.2

- Show editable Markdown immediately while the source module loads when restoring drafts with complex syntax such as tables.
- Keep page path suggestions in sync with server assignments for duplicate titles. Preserve paths entered before the editor loads.
- Resume autosaving new drafts after an upload is cancelled. Save subsequent edits before moving a newly saved draft to the trash.
- Retain the unpublished indicator when a publish response arrives after a later save. Recalculate title height when the editor width changes.

## 1.3.0-rc.1

- Added automatic draft creation, idempotent retries, and publish confirmation. Separated site and theme previews.
- Updated reading typography and the admin writing layout, with local appearance preferences.
- Added release comparison, rollback previews, storage summaries, and readiness checks.
- Added on-demand Markdown module loading and RSS settings. Schema 5 and render version 6.

## 1.2.0-rc.1

- Fixed backup restoration after deleting unused categories, historical category ID reuse, rebuilds after interrupted publishing, and checks before pruning.
- Stopped local draft writes when leaving the editor. Improved legacy draft recovery and Chinese title and excerpt length hints. Reserved the system error page path.
- Added gzip support for default theme styles and embedded admin assets. Improved table-of-contents generation for repeated headings.
- Introduced the Editorial default theme, archives, a table of contents, adjacent article navigation, and improved excerpts and SEO.
- Improved dashboard filtering, media management, revision comparison, theme previews, and mobile writing.
- Added tab-scoped recovery, conflict copies, and storage failure notices.
- Added release retention previews, manual protection, and interruption recovery. Improved manifest and static asset caching.
- Updated to schema 4 and render version 5. Back up before upgrading. See the [upgrade guide](docs/V1_2_UPGRADE.md).
