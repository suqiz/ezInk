# Known limitations

- Linux amd64 is the verified target. File locking and atomic symlink switching depend on Linux.
- The single-author model does not support multi-user permissions, comments, scheduled publishing, or an online marketplace. There is no external full-text search service.
- Images must be JPEG or PNG, up to 12 MiB per file and 16 million decoded pixels. Transparent derivatives may exceed the original size. Some historical media has only a re-encoded source.
- Complex Markdown can be edited in source mode. Visual edits to supported syntax may normalize markup and blank lines.
- Temporary recovery uses tab-scoped sessionStorage and is subject to browser quotas and session lifetime. Expired entries are cleared on access and signing out clears recovery data. Save important work to the server or download a copy.
- Backups are limited to 2 GiB of extracted data and 100,000 files. Releases do not share hard links. Pruning requires review and confirmation, and retained releases consume disk space.
- Imports do not download network attachments. Public snapshots cannot restore internal revisions or the full media library.
- With JavaScript disabled, basic forms and textareas remain available. Autosave, visual editing, and local recovery require JavaScript.
- Chromium testing covers keyboard input, responsive layout, and focus. Real mobile keyboards, input methods, and the full assistive technology experience still need device testing. No formal accessibility certification has been completed.

## v1.3 scope

Future-dated content is published immediately after confirmation. Backups are offline. Static search, release deduplication, WebP, and online backups remain candidates for future evaluation. Mobile acceptance used Chromium viewport simulation.
