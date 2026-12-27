package render

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ezink/internal/assets"
	"ezink/internal/store"
	"github.com/pelletier/go-toml/v2"
)

type Theme struct {
	Templates *template.Template
	CSS       string
	Assets    map[string][]byte
	Prefix    string
}
type themeConfig struct {
	Name       string   `toml:"name"`
	Template   string   `toml:"template"`
	Stylesheet string   `toml:"stylesheet"`
	Assets     []string `toml:"assets"`
}

func LoadTheme(dir, name string) (*Theme, error) {
	if !store.ValidSlug(name) {
		return nil, fmt.Errorf("invalid theme name")
	}
	var root fs.FS
	if name == "default" {
		var e error
		root, e = fs.Sub(assets.Files, "theme/default")
		if e != nil {
			return nil, e
		}
	} else {
		p := filepath.Join(dir, "themes", name)
		info, e := os.Lstat(p)
		if e != nil {
			return nil, e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("invalid theme directory")
		}
		root = os.DirFS(p)
	}
	// A trusted local theme may contain templates, but never follow symlinks.
	if e := fs.WalkDir(root, ".", func(p string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("theme symlink rejected: %s", p)
		}
		return nil
	}); e != nil {
		return nil, e
	}
	b, e := fs.ReadFile(root, "theme.toml")
	if e != nil {
		return nil, e
	}
	var c themeConfig
	if e = toml.Unmarshal(b, &c); e != nil {
		return nil, e
	}
	valid := func(p string) bool { return fs.ValidPath(p) && p != "." && !strings.Contains(p, "\\") }
	if !valid(c.Template) || !valid(c.Stylesheet) {
		return nil, fmt.Errorf("invalid theme paths")
	}
	source, e := fs.ReadFile(root, c.Template)
	if e != nil {
		return nil, e
	}
	if len(source) > 1<<20 {
		return nil, fmt.Errorf("template too large")
	}
	tmpl, e := template.New("theme").Parse(string(source))
	if e != nil {
		return nil, e
	}
	for _, n := range []string{"list", "single", "notfound"} {
		if tmpl.Lookup(n) == nil {
			return nil, fmt.Errorf("missing template %s", n)
		}
	}
	names := append([]string{c.Stylesheet}, c.Assets...)
	sort.Strings(names)
	files := map[string][]byte{}
	hash := sha256.New()
	hash.Write(source)
	for _, n := range names {
		if !valid(n) || n == c.Template || n == "theme.toml" {
			return nil, fmt.Errorf("invalid asset path")
		}
		if _, ok := files[n]; ok {
			return nil, fmt.Errorf("duplicate asset")
		}
		data, e := fs.ReadFile(root, n)
		if e != nil {
			return nil, e
		}
		if len(data) > 8<<20 {
			return nil, fmt.Errorf("asset too large")
		}
		files[n] = data
		fmt.Fprintf(hash, "%d:%s:%d:", len(n), n, len(data))
		hash.Write(data)
	}
	prefix := "/assets/" + hex.EncodeToString(hash.Sum(nil)) + "/"
	return &Theme{tmpl, prefix + path.Clean(c.Stylesheet), files, prefix}, nil
}

// SiteView and Category expose only public fields to theme templates.
type SiteView struct {
	Title, Subtitle, Author, License string
	Navigation                       []store.Nav
	Language                         string
	HasArchive                       bool
}
type Category struct{ Slug, Name string }

func PublicSite(s store.Site) SiteView {
	v := SiteView{Title: s.Title, Subtitle: s.Subtitle, Author: s.Author, License: s.License, Navigation: s.Navigation, Language: Language(s.Language)}
	for _, nav := range s.Navigation {
		if strings.TrimSuffix(nav.URL, "/") == "/archives" {
			v.HasArchive = true
		}
	}
	return v
}

type Post struct {
	Title, URL, Date, Published, Summary, Excerpt string
	Kind, Language, Year, ShortDate, Image        string
	Headings                                      []Heading
	Categories                                    []Category
	HTML                                          template.HTML
}
type View struct {
	Site                                                    SiteView
	Title, Description, Canonical, CSS, Heading, Prev, Next string
	Preview, ExcerptOnly                                    bool
	Post                                                    Post
	Posts                                                   []Post
	Older, Newer                                            *Post
	Years                                                   []Year
	Total                                                   int
	Language, Logo, Icon, Image, Type                       string
	Home, Unpublished                                       bool
	PreviewKind                                             string
}

func (t *Theme) Execute(name string, v View) ([]byte, error) {
	v.CSS = t.CSS
	if v.Language == "" {
		v.Language = Language(v.Site.Language)
	}
	if v.Type == "" {
		v.Type = "website"
	}
	if _, ok := t.Assets["ink.svg"]; ok && v.Icon == "" {
		v.Icon = t.Prefix + "ink.svg"
	}
	var b bytes.Buffer
	e := t.Templates.ExecuteTemplate(&b, name, v)
	return b.Bytes(), e
}
func DisplayDate(date, zone string) string {
	t, e := time.Parse(time.RFC3339, date)
	if e != nil {
		return date
	}
	loc, e := time.LoadLocation(zone)
	if e != nil {
		loc = time.UTC
	}
	return t.In(loc).Format("January 2, 2006")
}
