package web_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"ezink/internal/publish"
	"ezink/internal/store"
)

func TestArticlePreviewUsesPublishedSiteAndCategories(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	if err := c.s.SaveCategory(0, "field", "Field"); err != nil {
		t.Fatal(err)
	}
	site, err := c.s.Site(false)
	if err != nil {
		t.Fatal(err)
	}
	site.Title = "Public journal"
	site.Navigation = []store.Nav{{Label: "Public navigation", URL: "/archives"}}
	if err = c.s.SaveSite(site); err != nil {
		t.Fatal(err)
	}
	if _, err = c.p.Build(publish.Change{Site: true}); err != nil {
		t.Fatal(err)
	}
	cats, err := c.s.Categories()
	if err != nil {
		t.Fatal(err)
	}
	if err = c.s.SaveCategory(cats[0].ID, "field", "Draft category"); err != nil {
		t.Fatal(err)
	}
	site.Title = "Draft journal"
	site.Navigation = []store.Nav{{Label: "Draft navigation", URL: "/"}}
	if err = c.s.SaveSite(site); err != nil {
		t.Fatal(err)
	}
	id, rev, err := c.s.Save(0, store.Input{Kind: "post", Title: "A note", Body: "Public body", Date: "2025-01-01T00:00:00Z", Categories: []int64{cats[0].ID}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.p.Build(publish.Change{ContentID: id, Revision: rev}); err != nil {
		t.Fatal(err)
	}
	f := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"A note"}, "body": {"Unsaved body"}, "date": {"2025-01-01T00:00:00"}, "zone": {site.Timezone}, "category": {"1"}, "content_id": {"1"}}
	w := c.request("POST", "/admin/site-preview", f, true)
	c.expect(w, 200)
	for _, s := range []string{"Public journal", "Public navigation", "Field", "Unsaved body"} {
		if !strings.Contains(w.Body.String(), s) {
			t.Errorf("missing %q", s)
		}
	}
	for _, s := range []string{"Draft journal", "Draft navigation", "Draft category"} {
		if strings.Contains(w.Body.String(), s) {
			t.Errorf("unexpected %q", s)
		}
	}
	w = c.request("GET", "/admin/theme-preview", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Draft journal") || !strings.Contains(w.Body.String(), "Draft navigation") {
		t.Fatal("theme preview did not use draft settings")
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("preview cached")
	}
}

func TestCreateRequestIsIdempotent(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	page := c.request("GET", "/admin/content/new?kind=post", nil, false)
	match := regexp.MustCompile(`name="create_key" value="([^"]+)"`).FindStringSubmatch(page.Body.String())
	if len(match) != 2 {
		t.Fatal("missing creation key")
	}
	f := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"First"}, "body": {"First body"}, "date": {"2025-01-01T00:00:00"}, "zone": {"Asia/Shanghai"}, "create_key": {match[1]}}
	send := func() map[string]any {
		r := httptest.NewRequest("POST", c.cfg.BaseURL+"/admin/content", strings.NewReader(f.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", c.cfg.BaseURL)
		r.Header.Set("Accept", "application/json")
		for _, cookie := range c.cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		c.expect(w, 200)
		var data map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	first := send()
	f.Set("body", "Later input")
	replay := send()
	if first["id"] != replay["id"] || first["revision"] != replay["revision"] || replay["replayed"] != true {
		t.Fatal(first, replay)
	}
	contents, err := c.s.Contents()
	if err != nil || len(contents) != 1 {
		t.Fatal(contents, err)
	}
}

func TestFuturePublicationRequiresConfirmation(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	id, rev, err := c.s.Save(0, store.Input{Kind: "post", Title: "Future note", Body: "A note", Date: "2090-01-01T00:00:00Z"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	single := url.Values{"csrf": {csrf}, "revision": {fmt.Sprint(rev)}}
	w := c.request("POST", fmt.Sprintf("/admin/content/%d/publish", id), single, true)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Confirm publication") {
		t.Fatal("missing confirmation")
	}
	batch := url.Values{"csrf": {csrf}, "revision": {fmt.Sprintf("%d:%d", id, rev)}, "kind": {"post"}}
	c.expect(c.request("POST", "/admin/publish", batch, true), 200)
	content, err := c.s.Content(id)
	if err != nil || content.Published != 0 {
		t.Fatal("future content published without confirmation", err)
	}
	batch.Set("confirm_future", "1")
	c.expect(c.request("POST", "/admin/publish", batch, true), 303)
	content, err = c.s.Content(id)
	if err != nil || content.Published != rev {
		t.Fatal("confirmed revision not published", err)
	}
}

func TestHealthChecksDoNotCache(t *testing.T) {
	c := setup(t)
	for _, route := range []string{"/healthz", "/healthz/ready"} {
		w := c.request("GET", route, nil, false)
		c.expect(w, 200)
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s permits caching", route)
		}
	}
}
