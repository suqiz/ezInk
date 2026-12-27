# ezInk

ezInk is a self-hosted Markdown writing and static publishing platform for single authors. Built with Go and SQLite, it brings editing, revision history, media management, and publishing into one application. The admin interface, default theme, and database migrations are embedded in the binary. No Node.js, external database service, or CDN is required at runtime.

## Quick start

Install the Go version specified in `go.mod`, then build and start a local instance.

```bash
CGO_ENABLED=0 go build -buildvcs=false -trimpath -o ezink ./cmd/ezink
./ezink version
./ezink init --instance .local/ezink --addr 127.0.0.1:8081
./ezink serve --instance .local/ezink
```

Initialization prompts for an administrator password of at least 12 bytes. For automation, use `--password-file` with a regular file whose permissions are no broader than 0600. The instance directory must be empty or not yet exist.

Open the [admin interface](http://127.0.0.1:8081/admin/). Press Ctrl-C to stop the service. If the port is in use, choose another loopback port when initializing a new instance.

## Writing and publishing

1. Create a post or page and enter a title and body. Posts use a stable public ID. Page paths can be edited in content settings until publication.
2. Changes to the title and body, excerpt, or categories automatically create a server-side draft. Visual and Markdown modes share the same Markdown content. Use Markdown mode for complex syntax.
3. Preview the current body with Preview. Site Preview uses the published theme settings. The site settings page can preview pending theme changes. Publishing a revision leaves subsequent drafts private.
4. Filter and paginate content or publish in batches from the dashboard. Restore a historical revision as a new draft or recover deleted content from the trash.
5. Use Releases to roll back the public site. Review and protect any releases you want to keep before pruning.

Temporary recovery data is stored in the current browser tab. If a conflict occurs, compare or download a copy. Signing out clears local recovery data, so save important work to the server.

## Move a site to a new instance

1. Sign in to the existing site and choose **Backup & Restore → Download Full Backup**.
2. Initialize and start the destination instance, then sign in there. Under **Backup & Restore**, select the trusted `.tar.gz` file, confirm replacement and click **Restore from Backup**.
3. Sign in with the original site's administrator credentials. The destination keeps its own address, base URL and mode. No restart is required.

See [backup and restore](docs/BACKUP.md) for limits, proxy settings and recovery.

## Offline operations

Stop the instance service before running these commands. Use new output paths.

```bash
./ezink build --instance .local/ezink
./ezink media-backfill --instance .local/ezink
./ezink export markdown --instance .local/ezink --out .local/markdown-export
./ezink backup --instance .local/ezink --out .local/ezink-backup.tar.gz
./ezink restore .local/ezink-backup.tar.gz --into .local/ezink-restored
```

See the [WordPress import guide](docs/IMPORT.md) for migration instructions. Full backups contain account data, drafts, and original media. Restrict access and encrypt them at rest. Restoring clears sessions. Before upgrading, back up with the previous version and rehearse on an independent copy.

## Development and testing

```bash
go mod verify
go vet ./...
go test ./...
CGO_ENABLED=0 go test ./...
go test -race ./...
npm --prefix frontend ci --ignore-scripts
npm --prefix frontend run build
node frontend/roundtrip.mjs
```

Editor source files live in `frontend/` and generated assets in `internal/assets/admin/`. Browser regression tests require local Chromium and Playwright Core.

Run `bash scripts/build-release.sh` to build a Linux amd64 candidate and release archive. The script refuses to overwrite existing output. After extraction, verify the binary with `sha256sum -c SHA256SUMS`.

### Admin interface copy

Use title case for navigation, headings, buttons, action links and short toolbar names. Capitalize the first and last words and keep articles, coordinating conjunctions and prepositions lowercase in the middle. Examples include **Backup & Restore**, **Move to Trash** and **Download a Copy**. Keep verb particles capitalized in **Log In** and **Log Out**.

Use sentence case for field labels, select options, statuses, instructions and explanatory tooltips. Examples include **Site title**, **Newest first** and **Unsaved changes**. Preserve product names, acronyms and user content. Keep desktop, mobile, accessible names and dynamically created actions consistent.

## Documentation

- [v1.6 upgrade guide](docs/V1_6_UPGRADE.md), [rollback guide](docs/V1_6_ROLLBACK.md), [release notes](docs/V1_6_RELEASE_NOTES.md), and [performance and storage](docs/V1_6_PERFORMANCE.md)
- [Media Library and upgrade guide](docs/MEDIA_LIBRARY.md)
- [Configuration](docs/CONFIG.md), [themes](docs/THEMES.md), and [backup and restore](docs/BACKUP.md)
- [Operations](docs/OPERATIONS.md) and [known limitations](docs/LIMITATIONS.md)
- [Changelog](CHANGELOG.md)

## License

ezInk is licensed under the [MIT License](LICENSE). Third-party notices are available in [docs/licenses](docs/licenses/).
