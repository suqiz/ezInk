package web

import (
	"fmt"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezink/internal/publish"
	"ezink/internal/render"
	"ezink/internal/store"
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
	p := basePage(r, "Site settings")
	s, e := a.Store.Site(false)
	if e != nil {
		fail(w, e)
		return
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
	s := store.Site{Title: r.FormValue("title"), Subtitle: r.FormValue("subtitle"), Author: r.FormValue("author"), Timezone: r.FormValue("timezone"), License: r.FormValue("license"), Theme: r.FormValue("theme")}
	s.Language = r.FormValue("language")
	previous, err := a.Store.Site(false)
	if err != nil {
		fail(w, err)
		return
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
	http.Redirect(w, r, "/admin/settings", 303)
}
func (a *App) sitePublish(w http.ResponseWriter, r *http.Request) {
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
	http.Redirect(w, r, "/admin/settings", 303)
}
func (a *App) themePreview(w http.ResponseWriter, r *http.Request) {
	items, e := a.Store.ListContent(store.Filter{Kind: "post", Limit: 1})
	if e != nil {
		fail(w, e)
		return
	}
	rev := store.Revision{Kind: "post", Title: "Your first entry", Body: "A short introduction can set the scene for a longer essay.\n\n## The first paragraph\n\nUse *emphasis* and **strong text** to guide the reader.\n\n> A quotation stands apart from the main text.\n\n## Further reading\n\nA closing thought and a [link to the home page](/).", Date: store.Now()}
	if len(items) > 0 {
		rev, e = a.Store.Revision(items[0].Revision)
		if e != nil {
			fail(w, e)
			return
		}
	}
	a.previewRevision(w, rev, "Theme")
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
