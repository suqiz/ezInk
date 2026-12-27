package web

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezink/internal/media"
	"ezink/internal/publish"
	"ezink/internal/render"
	"ezink/internal/store"
	"github.com/go-chi/chi/v5"
	"golang.org/x/net/html"
)

func validateSite(s store.Site) error {
	if s.FeedLimit < 0 || s.FeedLimit > 100000 || (s.FeedMode != "" && s.FeedMode != "full" && s.FeedMode != "summary") {
		return fmt.Errorf("invalid feed settings")
	}
	if strings.TrimSpace(s.Title) == "" || len(s.Title) > 500 || len(s.Subtitle) > 1000 || len(s.Author) > 500 || len(s.License) > 500 {
		return fmt.Errorf("invalid site text")
	}
	if !store.ValidLanguage(s.Language) {
		return fmt.Errorf("invalid site language")
	}
	if _, e := time.LoadLocation(s.Timezone); e != nil || s.Timezone == "" {
		return fmt.Errorf("invalid timezone")
	}
	if !store.ValidSlug(s.Theme) {
		return fmt.Errorf("invalid theme name")
	}
	for _, n := range s.Navigation {
		if strings.TrimSpace(n.Label) == "" || len(n.Label) > 200 {
			return fmt.Errorf("invalid navigation label")
		}
		u, e := url.Parse(n.URL)
		if e != nil || strings.ContainsAny(n.URL, "\\\r\n") {
			return fmt.Errorf("invalid navigation URL")
		}
		local := strings.HasPrefix(n.URL, "/") && !strings.HasPrefix(n.URL, "//") && u.Host == "" && u.Scheme == ""
		remote := (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
		if !local && !remote {
			return fmt.Errorf("navigation must use a local path or HTTP URL")
		}
	}
	return nil
}
func (a *App) settingsGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Site Settings")
	s, e := a.Store.Site(false)
	if e != nil {
		fail(w, e)
		return
	}
	switch r.URL.Query().Get("status") {
	case "published":
		p.Message = "Settings and category names published."
	case "saved":
		p.Message = "Settings draft saved."
	}
	p.Site = s
	if p.Site.Language == "" {
		p.Site.Language = "en"
	}
	var lines []string
	for _, n := range s.Navigation {
		lines = append(lines, n.Label+" | "+n.URL)
	}
	p.Navigation = strings.Join(lines, "\n")
	a.show(w, "settings", p)
}
func (a *App) settingsPost(w http.ResponseWriter, r *http.Request) {
	publishNow := r.URL.Path == "/admin/settings/publish"
	// Older clients submit only a CSRF token to publish the saved draft.
	if publishNow && len(r.PostForm) == 1 && r.PostForm.Has("csrf") {
		a.publishSettings(w, r)
		return
	}
	s := store.Site{Title: r.FormValue("title"), Subtitle: r.FormValue("subtitle"), Author: r.FormValue("author"), Timezone: r.FormValue("timezone"), License: r.FormValue("license"), Theme: r.FormValue("theme")}
	s.Language = r.FormValue("language")
	previous, err := a.Store.Site(false)
	if err != nil {
		fail(w, err)
		return
	}
	s.Icon, s.Logo = previous.Icon, previous.Logo
	for name, dest := range map[string]*[]byte{"logo": &s.Logo, "icon": &s.Icon} {
		if r.FormValue("remove_"+name) == "1" {
			*dest = nil
		}
		if r.MultipartForm == nil || len(r.MultipartForm.File[name]) == 0 {
			continue
		}
		file, h, err := r.FormFile(name)
		if err != nil {
			fail(w, err)
			return
		}
		data, err := media.BrandImage(h.Filename, file)
		file.Close()
		if err != nil {
			fail(w, fmt.Errorf("invalid %s: %w", name, err))
			return
		}
		*dest = data
	}
	s.HomePostsPerPage = previous.HomePostsPerPage
	if r.PostForm.Has("home_posts_per_page") {
		s.HomePostsPerPage, err = strconv.Atoi(r.PostForm.Get("home_posts_per_page"))
		if err != nil || s.HomePostsPerPage < 1 || s.HomePostsPerPage > 1000 {
			fail(w, fmt.Errorf("homepage posts per page must be a whole number from 1 to 1000"))
			return
		}
	}
	s.FeedLimit, s.FeedMode = previous.FeedLimit, previous.FeedMode
	if r.Form.Has("feed_limit") {
		s.FeedLimit, err = strconv.Atoi(r.FormValue("feed_limit"))
		if err != nil {
			fail(w, fmt.Errorf("invalid feed limit"))
			return
		}
		s.FeedMode = r.FormValue("feed_mode")
	}
	if s.Language == "" {
		s.Language = "en"
	}
	for _, line := range strings.Split(r.FormValue("navigation"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "|", 2)
		if len(parts) != 2 {
			fail(w, fmt.Errorf("invalid navigation line"))
			return
		}
		s.Navigation = append(s.Navigation, store.Nav{Label: strings.TrimSpace(parts[0]), URL: strings.TrimSpace(parts[1])})
	}
	if e := validateSite(s); e != nil {
		fail(w, e)
		return
	}
	if e := a.Store.SaveSite(s); e != nil {
		fail(w, e)
		return
	}
	if publishNow {
		a.publishSettings(w, r)
		return
	}
	if r.FormValue("preview") == "1" {
		http.Redirect(w, r, "/admin/theme-preview", 303)
		return
	}
	http.Redirect(w, r, "/admin/settings?status=saved", 303)
}
func (a *App) publishSettings(w http.ResponseWriter, r *http.Request) {
	s, e := a.Store.Site(false)
	if e == nil {
		e = validateSite(s)
	}
	if e == nil {
		_, e = a.Publisher.Build(publish.Change{Site: true})
	}
	if e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/settings?status=published", 303)
}
func (a *App) themePreview(w http.ResponseWriter, r *http.Request) {
	target := r.URL.Query().Get("path")
	if target == "" {
		target = "/"
	}
	b, e := a.Publisher.Preview(target, a.resolvePreviewImage)
	if e != nil {
		fail(w, e)
		return
	}
	if target == "/feed" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
		return
	}
	doc, e := html.Parse(bytes.NewReader(b))
	if e != nil {
		fail(w, e)
		return
	}
	base, _ := url.Parse(a.Config.BaseURL)
	base.Path = target
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode || (n.Data != "a" && n.Data != "area") {
			continue
		}
		for i, attr := range n.Attr {
			if attr.Key != "href" || strings.HasPrefix(attr.Val, "#") {
				continue
			}
			u, err := base.Parse(attr.Val)
			if err != nil || !strings.EqualFold(u.Host, base.Host) || (u.Scheme != "http" && u.Scheme != "https") {
				n.Attr = append(n.Attr[:i], n.Attr[i+1:]...)
				n.Attr = append(n.Attr, html.Attribute{Key: "title", Val: "External links are disabled in preview"})
				break
			}
			path := strings.TrimSuffix(u.Path, "/")
			if path == "" {
				path = "/"
			}
			dest := url.URL{Path: "/admin/theme-preview", RawQuery: "path=" + url.QueryEscape(path), Fragment: u.Fragment}
			n.Attr[i].Val = dest.String()
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html.Render(w, doc)
}

func (a *App) branding(w http.ResponseWriter, r *http.Request) {
	s, err := a.Store.Site(r.URL.Query().Get("published") == "1")
	if err != nil {
		fail(w, err)
		return
	}
	var data []byte
	switch chi.URLParam(r, "kind") {
	case "logo":
		data = s.Logo
	case "icon":
		data = s.Icon
	}
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(data)
}
func (a *App) themeAsset(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	t, e := render.LoadTheme(a.Store.Dir, name)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	n := chi.URLParam(r, "*")
	b, ok := t.Assets[n]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if typ := mime.TypeByExtension(filepath.Ext(n)); typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	w.Write(b)
}
