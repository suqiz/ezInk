package web

import (
	"encoding/json"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"path"
	"reflect"
	"strconv"
	"strings"
	"time"

	"ezink/internal/auth"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func num(s string) int64       { n, _ := strconv.ParseInt(s, 10, 64); return n }
func id(r *http.Request) int64 { return num(chi.URLParam(r, "id")) }
func dashboardKind(kind string) string {
	switch kind {
	case "page", "all":
		return kind
	default:
		return "post"
	}
}
func (a *App) edit(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Edit Content")
	p.Editor = true
	loc, e := a.siteTime(&p)
	if e != nil {
		fail(w, e)
		return
	}
	if chi.URLParam(r, "id") == "" {
		kind := r.URL.Query().Get("kind")
		if kind != "page" {
			kind = "post"
		}
		p.Title = "New Post"
		if kind == "page" {
			p.Title = "New Page"
		}
		p.Action = "/admin/content"
		p.CreateKey = auth.Token()
		p.Revision = store.Revision{Kind: kind, Language: "", Date: time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)}
	} else {
		c, e := a.Store.Content(id(r))
		if e != nil {
			fail(w, e)
			return
		}
		rev, e := a.Store.Revision(c.Current)
		if e != nil {
			fail(w, e)
			return
		}
		p.Revision = rev
		p.Action = fmt.Sprintf("/admin/content/%d", c.ID)
	}
	t, e := time.Parse(time.RFC3339, p.Revision.Date)
	if e != nil {
		fail(w, e)
		return
	}
	p.Date = t.In(loc).Format("2006-01-02T15:04:05")
	cats, e := a.Store.Categories()
	if e != nil {
		fail(w, e)
		return
	}
	for _, c := range cats {
		if c.Name != c.PublishedName {
			p.SitePending = true
		}
		selected := false
		for _, old := range p.Revision.Categories {
			if old.ID == c.ID {
				selected = true
			}
		}
		p.Categories = append(p.Categories, category{c, selected})
	}
	publishedSite, e := a.Store.Site(true)
	if e != nil {
		fail(w, e)
		return
	}
	p.SitePending = p.SitePending || !reflect.DeepEqual(p.Site, publishedSite)
	a.show(w, "edit", p)
}
func (a *App) save(w http.ResponseWriter, r *http.Request) {
	t, e := a.formDate(r)
	if e != nil {
		fail(w, e)
		return
	}
	in := store.Input{Kind: r.FormValue("kind"), Title: r.FormValue("title"), Slug: r.FormValue("slug"), AutoSlug: r.FormValue("slug_auto") == "1", Body: r.FormValue("body"), Summary: r.FormValue("summary"), Language: r.FormValue("language"), Date: t.UTC().Format(time.RFC3339), Baseline: num(r.FormValue("baseline"))}
	// Textareas normalize line endings. Preserve the stored bytes when the
	// submitted body is unchanged, including in the no-JavaScript form.
	if !r.Form.Has("language") {
		in.Language = "en"
	}
	if id(r) != 0 && in.Baseline != 0 {
		if old, err := a.Store.Revision(in.Baseline); err == nil && old.ContentID == id(r) {
			if !r.Form.Has("language") {
				in.Language = old.Language
			}
			normalize := func(v string) string { return strings.ReplaceAll(strings.ReplaceAll(v, "\r\n", "\n"), "\r", "\n") }
			if normalize(in.Body) == normalize(old.Body) {
				in.Body = old.Body
			}
		}
	}
	for _, v := range r.Form["category"] {
		in.Categories = append(in.Categories, num(v))
	}
	key := r.FormValue("create_key")
	if key != "" && (len(key) != 43 || strings.Trim(key, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_") != "") {
		http.Error(w, "Invalid creation key", http.StatusBadRequest)
		return
	}
	var cid, rev int64
	replayed := false
	if id(r) == 0 && key != "" {
		cid, rev, e = a.Store.Creation(key)
		if e == nil {
			replayed = true
		} else if store.IsMissing(e) {
			cid, rev, e = a.Store.Create(key, in)
		}
	} else {
		cid, rev, e = a.Store.Save(id(r), in, 0)
	}
	if e != nil {
		fail(w, e)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		saved, err := a.Store.Revision(rev)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": cid, "public_id": saved.PublicID, "revision": rev, "slug": saved.Slug, "published": saved.Published, "replayed": replayed})
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/content/%d", cid), 303)
}
func (a *App) contentAction(w http.ResponseWriter, r *http.Request) {
	cid := id(r)
	c, e := a.Store.Content(cid)
	if e != nil {
		fail(w, e)
		return
	}
	action := path.Base(r.URL.Path)
	switch action {
	case "publish":
		if !a.confirmPublication(w, r, []string{r.FormValue("revision")}) {
			return
		}
		_, e = a.Publisher.Build(publish.Change{ContentID: cid, Revision: num(r.FormValue("revision"))})
	case "withdraw":
		_, e = a.Publisher.Build(publish.Change{ContentID: cid, Withdraw: true})
	case "trash":
		if c.Published != 0 {
			_, e = a.Publisher.Build(publish.Change{ContentID: cid, Withdraw: true})
		}
		if e == nil {
			e = a.Store.Trash(cid)
		}
	}
	if e != nil {
		fail(w, e)
		return
	}
	if action == "trash" {
		http.Redirect(w, r, "/admin/?trashed=1", 303)
	} else {
		http.Redirect(w, r, fmt.Sprintf("/admin/content/%d", cid), 303)
	}
}
func (a *App) restore(w http.ResponseWriter, r *http.Request) {
	rev, e := a.Store.Revision(num(r.FormValue("revision")))
	if e != nil {
		fail(w, e)
		return
	}
	if rev.ContentID != id(r) {
		http.Error(w, "Invalid revision", 400)
		return
	}
	in := store.Input{Kind: rev.Kind, Title: rev.Title, Slug: rev.Slug, Body: rev.Body, Summary: rev.Summary, Language: rev.Language, Date: rev.Date, Baseline: num(r.FormValue("baseline")), ForceRevision: true}
	for _, c := range rev.Categories {
		in.Categories = append(in.Categories, c.ID)
	}
	_, _, e = a.Store.Save(id(r), in, 0)
	if e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/content/%d", id(r)), 303)
}
func (a *App) categoriesGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Categories")
	cats, e := a.Store.Categories()
	if e != nil {
		fail(w, e)
		return
	}
	for _, c := range cats {
		p.Categories = append(p.Categories, category{Category: c})
	}
	a.show(w, "categories", p)
}
func (a *App) categoriesPost(w http.ResponseWriter, r *http.Request) {
	var e error
	if r.FormValue("delete") == "1" {
		e = a.Store.DeleteCategory(num(r.FormValue("id")))
	} else {
		e = a.Store.SaveCategory(num(r.FormValue("id")), r.FormValue("slug"), r.FormValue("name"))
	}
	if e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/categories", 303)
}
func (a *App) batchPublish(w http.ResponseWriter, r *http.Request) {
	values := r.Form["revision"]
	if len(values) == 0 || len(values) > 1000 {
		http.Error(w, "Select revisions to publish", 400)
		return
	}
	revisions := map[int64]int64{}
	for _, v := range values {
		parts := strings.Split(v, ":")
		if len(parts) != 2 {
			http.Error(w, "Invalid revision", 400)
			return
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		rev, e := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || e != nil || id <= 0 || rev <= 0 || revisions[id] != 0 {
			http.Error(w, "Invalid revision", 400)
			return
		}
		revisions[id] = rev
	}
	var ids []string
	for _, rev := range revisions {
		ids = append(ids, strconv.FormatInt(rev, 10))
	}
	if !a.confirmPublication(w, r, ids) {
		return
	}
	if _, e := a.Publisher.Build(publish.Change{Revisions: revisions}); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/?kind="+dashboardKind(r.FormValue("kind")), 303)
}

// A future date is a display date. Publication takes effect immediately.
func (a *App) confirmPublication(w http.ResponseWriter, r *http.Request, revisions []string) bool {
	future := false
	var titles []string
	for _, value := range revisions {
		rev, err := a.Store.Revision(num(value))
		if err != nil {
			fail(w, err)
			return false
		}
		date, err := time.Parse(time.RFC3339, rev.Date)
		if err != nil {
			fail(w, err)
			return false
		}
		future = future || date.After(time.Now())
		titles = append(titles, rev.Title+" · "+rev.Date)
	}
	if !future || r.FormValue("confirm_future") == "1" {
		return true
	}
	p := basePage(r, "Confirm Publication")
	p.ConfirmAction = r.URL.Path
	p.ConfirmValues = r.Form["revision"]
	p.ConfirmTitles = titles
	a.show(w, "confirm-publication", p)
	return false
}
