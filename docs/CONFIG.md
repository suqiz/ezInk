# Configuration

The instance root contains `config.toml`, which sets the listen address, site URL, and runtime mode.

```toml
addr = "127.0.0.1:8081"
base_url = "http://127.0.0.1:8081"
mode = "preview"
```

The listen address must be a loopback IP and port. In preview mode, the URL must match the listen address and responses include noindex. Production mode requires a trusted HTTPS reverse proxy, for example

```toml
addr = "127.0.0.1:18081"
base_url = "https://example.org"
mode = "production"
```

The proxy must pass the configured Host and overwrite client-supplied X-Real-IP. Production session cookies use Secure. Stop the instance before changing its configuration, then run build to update generated links.

Site title, language, time zone, copyright, navigation, and theme settings are stored in SQLite. Enter navigation items as `Label | URL`, one per line. Root-relative paths and HTTP or HTTPS URLs without credentials are supported. Internal targets must exist in the same release.

## Instance layout

- `private/ezink.db` stores content, accounts, sessions, and release state.
- `private/media/` stores private originals and derivatives.
- `themes/` holds trusted local themes.
- `releases/` holds immutable releases and manifests.
- `current` points to the current public release.
- `backups/` holds pre-migration database backups.

Never serve the instance root as a static website. Restrict access to databases, backups, and originals.

## RSS

Site settings support an item limit and full-text or excerpt mode. A limit of 0 includes all items. Older instances retain all items and full text by default. Publish the settings explicitly to apply changes.
