# WordPress import

Prepare an authorized WXR file and a copy of the uploads directory. The importer does not download attachments. Each `_wp_attached_file` must point to a regular file within the supplied copy. Path traversal and symlinks are rejected. JPEG and PNG are supported.

Run a dry run first and write the JSON report to a private location. The report identifies missing images, invalid dates, duplicate IDs, path conflicts, and local modifications. Unknown Gutenberg blocks produce warnings while recognized HTML is converted. Supported content includes paragraphs, headings, lists, links, emphasis, images, captions, code, superscript, and subscript. The extensions `^{text}` and `~{text}` render superscript and subscript.

The `--timezone` option applies to records without GMT dates and defaults to Asia/Shanghai. Imported content starts as drafts. Source IDs become stable public IDs unless a conflict is reported. Repeated imports reuse mapped content and media. A changed source creates a new draft when the local content is unchanged. Locally modified content is skipped and reported as a conflict. Published page paths cannot be edited directly.

Reports contain titles, URLs, dates, images, links, and warnings. Treat them as sensitive. Blocked items or conflicts produce a nonzero exit status. Apply may already have imported other valid items, so review the report before rerunning.

Public page snapshots cannot recover the WordPress database, revisions, full media library, accounts, or other internal data. Keep a full WordPress backup.

Imported attachments use the same image pipeline as admin uploads. Original bytes remain private and public derivatives have metadata removed. Protect reports and export directories.
