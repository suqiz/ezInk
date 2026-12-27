package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"ezink/internal/store"
	"github.com/go-chi/chi/v5"
)

const pageSize = 20

func (p *page) paging(r *http.Request) int {
	q := r.URL.Query()
	p.Search = q.Get("q")
	p.Status = q.Get("status")
	p.Sort = q.Get("sort")
	p.Page = int(num(q.Get("page")))
	if p.Page < 1 || p.Page > 1000000 {
		p.Page = 1
	}
	return (p.Page - 1) * pageSize
}

func (p *page) links(r *http.Request, count int) int {
	q := r.URL.Query()
	link := func(n int) string {
		q.Set("page", strconv.Itoa(n))
		return r.URL.Path + "?" + q.Encode()
	}
	if p.Page > 1 {
		p.Previous = link(p.Page - 1)
	}
	if count > pageSize {
		p.Next = link(p.Page + 1)
		return pageSize
	}
	return count
}

func (a *App) siteTime(p *page) (*time.Location, error) {
	s, e := a.Store.Site(false)
	if e != nil {
		return nil, e
	}
	if s.Language == "" {
		s.Language = "en"
	}
	p.Site = s
	return time.LoadLocation(s.Timezone)
}

func displayTime(value string, loc *time.Location) string {
	t, e := time.Parse(time.RFC3339Nano, value)
	if e != nil {
		return value
	}
	return t.In(loc).Format("Jan 2, 2006 · 15:04")
}

func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	a.list(w, r, false)
}

func (a *App) trash(w http.ResponseWriter, r *http.Request) {
	a.list(w, r, true)
}

func (a *App) list(w http.ResponseWriter, r *http.Request, trash bool) {
	p := basePage(r, "Dashboard")
	loc, e := a.siteTime(&p)
	if e != nil {
		fail(w, e)
		return
	}
	if r.URL.Query().Get("trashed") == "1" {
		p.Message = "Moved to Trash. You can restore it as a draft from Trash."
	}
	p.ContentKind = dashboardKind(r.URL.Query().Get("kind"))
	offset := p.paging(r)
	name := "dashboard"
	if trash {
		p.Title = "Trash"
		name = "trash"
		p.ContentKind = "all"
	} else if offset == 0 && p.Status == "" && p.Search == "" {
		p.Recent, e = a.Store.ListContent(store.Filter{Kind: p.ContentKind, Status: "writing", Limit: 3})
		if e != nil {
			fail(w, e)
			return
		}
		for i := range p.Recent {
			p.Recent[i].Updated = displayTime(p.Recent[i].Updated, loc)
		}
	}
	items, e := a.Store.ListContent(store.Filter{Kind: p.ContentKind, Status: p.Status, Sort: p.Sort, Search: p.Search, Limit: pageSize + 1, Offset: offset, Trash: trash})
	if e != nil {
		fail(w, e)
		return
	}
	p.Items = items[:p.links(r, len(items))]
	for i := range p.Items {
		p.Items[i].Updated = displayTime(p.Items[i].Updated, loc)
	}
	a.show(w, name, p)
}

func (a *App) untrash(w http.ResponseWriter, r *http.Request) {
	if e := a.Store.RestoreTrash(id(r), num(r.FormValue("baseline"))); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/admin/content/%d", id(r)), 303)
}

func (a *App) history(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Revision history")
	p.ContentID = id(r)
	c, e := a.Store.Content(p.ContentID)
	if e != nil {
		fail(w, e)
		return
	}
	loc, e := a.siteTime(&p)
	if e != nil {
		fail(w, e)
		return
	}
	p.Revision.ID = c.Current
	p.Revision.Published = c.Published
	revs, e := a.Store.RevisionList(c.ID, p.paging(r), pageSize+1)
	if e != nil {
		fail(w, e)
		return
	}
	p.History = revs[:p.links(r, len(revs))]
	for i := range p.History {
		p.History[i].Created = displayTime(p.History[i].Created, loc)
	}
	if n := num(r.URL.Query().Get("revision")); n > 0 {
		old, e := a.Store.Revision(n)
		if e != nil || old.ContentID != c.ID {
			http.NotFound(w, r)
			return
		}
		current, e := a.Store.Revision(c.Current)
		if e != nil {
			fail(w, e)
			return
		}
		p.Selected = old
		p.Diff = diff(old.Body, current.Body)
	}
	a.show(w, "history", p)
}

type mediaTab struct {
	Label, URL string
	Count      int
	Active     bool
}

func mediaBack(raw string) string {
	u, e := url.Parse(raw)
	if e != nil || u.IsAbs() || u.Host != "" || u.Path != "/admin/media" || u.Fragment != "" || strings.ContainsAny(raw, "\\\r\n") {
		return "/admin/media"
	}
	return u.String()
}

func mediaFilter(r *http.Request, loc *time.Location) (store.MediaFilter, error) {
	q := r.URL.Query()
	f := store.MediaFilter{Search: strings.TrimSpace(q.Get("q")), Usage: q.Get("usage"), Month: q.Get("month"), Type: q.Get("type"), Collection: q.Get("collection"), Sort: q.Get("sort"), Location: loc, Limit: pageSize + 1}
	if len(f.Search) > 512 {
		return f, fmt.Errorf("Search is too long.")
	}
	if f.Usage != "" && f.Usage != "all" && f.Usage != "in-use" && f.Usage != "unused" {
		return f, fmt.Errorf("Invalid usage filter.")
	}
	if f.Type != "" && f.Type != "all" && f.Type != "jpeg" && f.Type != "png" {
		return f, fmt.Errorf("Invalid image type.")
	}
	if f.Sort != "" && f.Sort != "newest" && f.Sort != "oldest" && f.Sort != "largest" && f.Sort != "smallest" {
		return f, fmt.Errorf("Invalid sort.")
	}
	if f.Month != "" && f.Month != "unknown" {
		if _, e := time.Parse("2006-01", f.Month); e != nil {
			return f, fmt.Errorf("Invalid month.")
		}
	}
	if f.Collection != "" && f.Collection != "all" && f.Collection != "uncategorized" && num(f.Collection) <= 0 {
		return f, fmt.Errorf("Invalid collection.")
	}
	return f, nil
}

func (a *App) mediaDetails(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Image details")
	p.Detail = chi.URLParam(r, "id")
	p.Back = mediaBack(r.URL.Query().Get("back"))
	result, e := a.Store.MediaPage(store.MediaFilter{IDs: []string{p.Detail}, Limit: 1})
	if e != nil {
		fail(w, e)
		return
	}
	if len(result.Images) != 1 {
		http.NotFound(w, r)
		return
	}
	p.Items, e = a.Store.References(p.Detail)
	if e != nil {
		fail(w, e)
		return
	}
	p.Media = result.Images
	p.Collections, e = a.Store.Collections()
	if e != nil {
		fail(w, e)
		return
	}
	members, e := a.Store.MediaCollections(p.Detail)
	if e != nil {
		fail(w, e)
		return
	}
	p.SelectedCollections = map[int64]bool{}
	for _, id := range members {
		p.SelectedCollections[id] = true
	}
	a.show(w, "media-detail", p)
}

func (a *App) mediaGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Media")
	loc, e := a.siteTime(&p)
	if e != nil {
		fail(w, e)
		return
	}
	f, e := mediaFilter(r, loc)
	if e != nil {
		http.Error(w, e.Error(), 400)
		return
	}
	p.Page = int(num(r.URL.Query().Get("page")))
	if p.Page < 1 || p.Page > 1000000 {
		p.Page = 1
	}
	f.Offset = (p.Page - 1) * pageSize
	result, e := a.Store.QueryMedia(f)
	if e != nil {
		fail(w, e)
		return
	}
	total := result.All
	if f.Usage == "in-use" {
		total = result.InUse
	}
	if f.Usage == "unused" {
		total = result.Unused
	}
	if p.Page > 1 && f.Offset >= total {
		q := r.URL.Query()
		last := (total + pageSize - 1) / pageSize
		if last < 1 {
			last = 1
		}
		q.Set("page", strconv.Itoa(last))
		http.Redirect(w, r, "/admin/media?"+q.Encode(), 303)
		return
	}
	p.MediaFilter = f
	p.MediaResult = result
	p.Search = f.Search
	p.Media = result.Images[:p.links(r, len(result.Images))]
	p.Back = mediaBack(r.URL.RequestURI())
	for i := range p.Media {
		item := &p.Media[i]
		item.Created = displayTime(item.Created, loc)
		if item.Size >= 0 {
			item.SizeLabel = humanBytes(item.Size)
		} else {
			item.SizeLabel = "Size unknown"
		}
	}
	p.Collections, e = a.Store.Collections()
	if e != nil {
		fail(w, e)
		return
	}
	p.Months, e = a.Store.MediaMonths(loc)
	if e != nil {
		fail(w, e)
		return
	}
	for _, v := range []struct {
		key, label string
		count      int
	}{{"", "All", result.All}, {"in-use", "In use", result.InUse}, {"unused", "Unused", result.Unused}} {
		q := r.URL.Query()
		q.Del("page")
		q.Del("usage")
		if v.key != "" {
			q.Set("usage", v.key)
		}
		active := f.Usage == v.key || (v.key == "" && f.Usage == "all")
		p.MediaTabs = append(p.MediaTabs, mediaTab{v.label, "/admin/media?" + q.Encode(), v.count, active})
	}
	a.show(w, "media", p)
}
