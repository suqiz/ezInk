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

Render version 7 exposes an optional `{{.Logo}}` image URL for the site title and sets `{{.Icon}}` to the uploaded browser icon or the theme's ink.svg fallback. Omit the MIME type on the icon link so both PNG and SVG work. The default theme keeps the title alone when the logo is empty.

In Site settings, **Save & preview** saves a draft and opens the home page with published posts and pages. Local links stay in the private preview. External links are disabled. **Save & publish** applies the form and pending category names. RSS feed entries only limits /feed. **Homepage posts per page** sets the homepage page size independently (1–1,000, default 10). Category pages continue to show up to ten posts.
