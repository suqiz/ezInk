# ezInk 1.6.0

The default theme gives each homepage article the same typographic treatment and refines reading, mobile and dark appearances. The editor shows an estimated word count and reading time, clarifies preview sources, and improves publication and batch-action feedback.

Publishing batches revision reads, uses a bounded disposable Markdown cache for eligible content, and reuses a previous page only when its complete theme inputs match. A full rendering path remains available internally for verification and restore. On Linux, unchanged files may share copy-on-write blocks with the previous release; other filesystems and unsupported kernels use normal writes. These files have separate inodes, and their content is checked before use. See [performance and storage](V1_6_PERFORMANCE.md) for measurement methodology and limitations.

Database schema remains 7; render version is 8. Before upgrading, create a full backup using the old program and rehearse on an independent copy. See [upgrade](V1_6_UPGRADE.md) and [rollback](V1_6_ROLLBACK.md).
