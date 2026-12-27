# Themes

The default theme is embedded in the program. Place custom themes under the instance's `themes/<name>/` directory. Install only trusted local files because templates are trusted code. See `examples/theme/minimal/`. Theme directory names may contain lowercase letters, digits, and hyphens. Symlinks are forbidden.

```toml
name = "Minimal"
template = "layout.html"
stylesheet = "style.css"
assets = ["images/logo.png"]
```

Omit assets when no additional files are needed. Templates and assets must stay within the theme directory. Asset URLs include a digest of the theme content. CSS can reference declared assets using relative paths.

Templates use Go's html/template and must define list, single, and notfound. The optional archive template supports yearly archives and defaults to list. See `internal/render/` for public view fields. The HTML compatibility field remains available for full content, and Excerpt provides the summary. The default theme includes summaries, a table of contents, adjacent article navigation, archives, light and dark preferences, and script-free reading.

Preview the theme in the admin interface, then save and publish the settings. Missing themes, template errors, and invalid internal links prevent switching. Use a new directory name when updating a published theme and retain old directories for historical releases.

## v1.3 default theme

Typography, colors, and static output were updated in render version 6. Older custom themes may still define only list, single, and notfound. Theme Preview reads pending settings. Site Preview reads published settings.
