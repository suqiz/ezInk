package web

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"ezink/internal/render"
	"ezink/internal/store"
)

func (a *App) render(w http.ResponseWriter, r *http.Request) {
	b, e := render.MarkdownResponsive(r.FormValue("body"), a.resolvePreviewImage)
	if e != nil {
		fail(w, e)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, b)
}
func (a *App) preview(w http.ResponseWriter, r *http.Request) {
	var rev store.Revision
	if r.Method == http.MethodPost {
		t, e := a.formDate(r)
		if e != nil {
			fail(w, e)
			return
		}
		rev = store.Revision{Kind: r.FormValue("kind"), Title: r.FormValue("title"), Slug: r.FormValue("slug"), Body: r.FormValue("body"), Summary: r.FormValue("summary"), Language: r.FormValue("language"), Date: t.UTC().Format(time.RFC3339)}
		if cid := num(r.FormValue("content_id")); cid != 0 {
			c, err := a.Store.Content(cid)
			if err != nil || c.Kind != rev.Kind {
				http.Error(w, "Invalid content", http.StatusBadRequest)
				return
			}
			rev.ContentID, rev.PublicID = c.ID, c.PublicID
		}
		cats, e := a.Store.Categories()
		if e != nil {
			fail(w, e)
			return
		}
		for _, c := range cats {
			for _, id := range r.Form["category"] {
				if c.ID == num(id) {
					if c.PublishedName != "" {
						c.Name = c.PublishedName
					}
					rev.Categories = append(rev.Categories, c)
				}
			}
		}
	} else {
		c, e := a.Store.Content(num(r.URL.Query().Get("id")))
		if e != nil {
			fail(w, e)
			return
		}
		rev, e = a.Store.Revision(c.Current)
		if e != nil {
			fail(w, e)
			return
		}
	}
	a.previewRevision(w, rev, "Site")
}

func (a *App) previewRevision(w http.ResponseWriter, rev store.Revision, kind string) {
	s, e := a.Store.Site(kind == "Site")
	if e != nil {
		fail(w, e)
		return
	}
	if kind == "Site" {
		for i, c := range rev.Categories {
			if c.PublishedName != "" {
				rev.Categories[i].Name = c.PublishedName
			}
		}
	}
	t, e := render.LoadTheme(a.Store.Dir, s.Theme)
	if e != nil {
		fail(w, e)
		return
	}
	css := strings.TrimPrefix(t.CSS, t.Prefix)
	t.Prefix = "/admin/theme-asset/" + s.Theme + "/"
	t.CSS = t.Prefix + css
	body, e := render.MarkdownResponsive(rev.Body, a.resolvePreviewImage)
	if e != nil {
		fail(w, e)
		return
	}
	post := render.MakePost(s, rev, body)
	v := render.View{Site: render.PublicSite(s), Title: post.Title, Description: post.Excerpt, Language: post.Language, Post: post, Preview: true, PreviewKind: kind}
	suffix := ""
	if kind == "Site" {
		suffix = "?published=1"
	}
	if len(s.Logo) > 0 {
		v.Logo = "/admin/branding/logo" + suffix
	}
	if len(s.Icon) > 0 {
		v.Icon = "/admin/branding/icon" + suffix
	}
	if kind == "Site" {
		if rev.PublicID == 0 && rev.Kind == "post" {
			v.Post.URL = ""
		} else {
			v.Canonical = strings.TrimSuffix(a.Config.BaseURL, "/") + post.URL
		}
		if rev.Kind == "post" && rev.PublicID != 0 {
			if e = a.previewNeighbors(&v, rev, s); e != nil {
				fail(w, e)
				return
			}
		}
		if post.Image != "" {
			v.Image = strings.TrimSuffix(a.Config.BaseURL, "/") + post.Image
		}
		if rev.Kind == "post" {
			v.Type = "article"
		}
	}
	b, e := t.Execute("single", v)
	if e != nil {
		fail(w, e)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(b)
}

// Match the publisher's date and public ID ordering, replacing only this
// content's published revision with the in-editor version.
func (a *App) previewNeighbors(v *render.View, rev store.Revision, site store.Site) error {
	pointers, err := a.Store.Published()
	if err != nil {
		return err
	}
	var posts []store.Revision
	for cid, rid := range pointers {
		if cid == rev.ContentID {
			continue
		}
		var r store.Revision
		err = a.Store.DB.QueryRow(`SELECT c.public_id,r.date,r.title FROM revisions r JOIN content c ON c.id=r.content_id WHERE r.id=? AND c.kind='post'`, rid).Scan(&r.PublicID, &r.Date, &r.Title)
		if store.IsMissing(err) {
			continue
		}
		if err != nil {
			return err
		}
		posts = append(posts, r)
	}
	posts = append(posts, rev)
	sort.Slice(posts, func(i, j int) bool {
		if posts[i].Date == posts[j].Date {
			return posts[i].PublicID > posts[j].PublicID
		}
		return posts[i].Date > posts[j].Date
	})
	for i, r := range posts {
		if r.PublicID != rev.PublicID {
			continue
		}
		neighbor := func(r store.Revision) *render.Post {
			return &render.Post{Title: r.Title, URL: fmt.Sprintf("/archives/%d", r.PublicID)}
		}
		if i > 0 {
			v.Newer = neighbor(posts[i-1])
		}
		if i+1 < len(posts) {
			v.Older = neighbor(posts[i+1])
		}
		break
	}
	return nil
}
