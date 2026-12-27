# ezInk 1.3.0-rc.2

This candidate is intended for validation on an independent copy. Production deployment requires authorization.

- Added automatic creation of new drafts, idempotent retries, recovery copies, and pre-publish checks.
- Site Preview reflects published settings. Theme Preview separately shows pending settings.
- Updated the default theme and admin writing layout, with admin appearance preferences.
- Added release comparison, rollback impact review, on-demand storage summaries, and readiness checks.
- Loaded Markdown modules on demand and added RSS item and full-text settings.
- Updated to schema 5 and render version 6. Existing public URLs and revision history are retained.

## rc.2 fixes

- Show editable Markdown immediately while the source module loads when restoring drafts with tables or other complex syntax.
- Keep duplicate-title page path suggestions aligned with server assignments and preserve paths entered before the editor loads.
- Resume autosave after upload cancellation. Save subsequent edits before moving a newly saved draft to the trash.
- Preserve the unpublished indicator when a publish response arrives after a later save. Recalculate title height when editor width changes.

Take a full backup before upgrading. See the [upgrade guide](V1_3_UPGRADE.md) and [rollback guide](V1_3_ROLLBACK.md).
