package web_test

import (
	"bytes"
	"encoding/json"
	"ezink/internal/media"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/publish"
	"ezink/internal/store"
	"ezink/internal/web"
)

const testPassword = "synthetic test password only"

func TestProductionBoundary(t *testing.T) {
	c := setup(t)
	cfg := config.Config{Addr: "127.0.0.1:19081", BaseURL: "https://blog.example.org", Mode: "production"}
	app, err := web.New(c.s, c.p, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := app.Handler()
	req := httptest.NewRequest("GET", cfg.BaseURL+"/admin/login", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || len(w.Result().Cookies()) != 1 {
		t.Fatalf("login response %d", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure production cookie")
	}
	req = httptest.NewRequest("GET", "http://127.0.0.1:19081/healthz", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 421 {
		t.Fatalf("unexpected host status %d", w.Code)
	}
	req = httptest.NewRequest("POST", cfg.BaseURL+"/admin/login", strings.NewReader("csrf=x"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://other.example")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("unexpected origin status %d", w.Code)
	}
}

type client struct {
	t       *testing.T
	h       http.Handler
	cookies map[string]*http.Cookie
	cfg     config.Config
	s       *store.Store
	p       *publish.Publisher
}

func setup(t *testing.T) *client {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "instance with spaces")
	cfg := config.Default()
	if e := instance.Init(dir, cfg, "writer", testPassword); e != nil {
		t.Fatal(e)
	}
	if e := instance.Init(dir, cfg, "writer", testPassword); e == nil {
		t.Fatal("init overwrote instance")
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	p := &publish.Publisher{Store: s, Dir: dir, BaseURL: cfg.BaseURL}
	if e = p.Recover(); e != nil {
		t.Fatal(e)
	}
	a, e := web.New(s, p, cfg)
	if e != nil {
		t.Fatal(e)
	}
	return &client{t, a.Handler(), map[string]*http.Cookie{}, cfg, s, p}
}
func (c *client) request(method, path string, v url.Values, origin bool) *httptest.ResponseRecorder {
	c.t.Helper()
	var body string
	if v != nil {
		body = v.Encode()
	}
	r := httptest.NewRequest(method, c.cfg.BaseURL+path, strings.NewReader(body))
	if v != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin {
		r.Header.Set("Origin", c.cfg.BaseURL)
	}
	for _, cookie := range c.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(c.cookies, cookie.Name)
		} else {
			c.cookies[cookie.Name] = cookie
		}
	}
	return w
}
func (c *client) expect(w *httptest.ResponseRecorder, status int) {
	c.t.Helper()
	if w.Code != status {
		c.t.Fatalf("status %d, want %d: %s", w.Code, status, w.Body.String())
	}
}
func (c *client) login() string {
	w := c.request("GET", "/admin/login", nil, false)
	c.expect(w, 200)
	token := c.cookies["ezink_login"].Value
	w = c.request("POST", "/admin/login", url.Values{"csrf": {token}, "username": {"writer"}, "password": {testPassword}}, true)
	c.expect(w, 303)
	w = c.request("GET", "/admin/", nil, false)
	c.expect(w, 200)
	m := regexp.MustCompile(`name="csrf" value="([^"]+)"`).FindStringSubmatch(w.Body.String())
	if len(m) != 2 {
		c.t.Fatal("missing csrf")
	}
	return m[1]
}
func TestAdminAccountChange(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	other := &client{t: t, h: c.h, cookies: map[string]*http.Cookie{}, cfg: c.cfg, s: c.s, p: c.p}
	other.login()
	w := c.request("GET", "/admin/account", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), `value="writer"`) {
		t.Fatal("current username missing")
	}
	form := url.Values{"csrf": {csrf}, "username": {"editor"}, "current_password": {"wrong"}, "password": {"new synthetic password"}, "confirm_password": {"new synthetic password"}}
	c.expect(c.request("POST", "/admin/account", form, false), 403)
	w = c.request("POST", "/admin/account", form, true)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "current password is incorrect") {
		t.Fatal("incorrect password accepted")
	}
	form.Set("current_password", testPassword)
	form.Set("confirm_password", "different password")
	w = c.request("POST", "/admin/account", form, true)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "do not match") {
		t.Fatal("mismatched passwords accepted")
	}
	form.Set("password", "short")
	form.Set("confirm_password", "short")
	w = c.request("POST", "/admin/account", form, true)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "12 to 1024") {
		t.Fatal("short password accepted")
	}
	form.Set("password", "new synthetic password")
	form.Set("confirm_password", "new synthetic password")
	w = c.request("POST", "/admin/account", form, true)
	c.expect(w, 303)
	if w.Header().Get("Location") != "/admin/login?changed=1" {
		t.Fatal(w.Header())
	}
	other.expect(other.request("GET", "/admin/", nil, false), 303)
	c.expect(c.request("GET", "/admin/", nil, false), 303)
	c.expect(c.request("GET", "/admin/login", nil, false), 200)
	token := c.cookies["ezink_login"].Value
	c.expect(c.request("POST", "/admin/login", url.Values{"csrf": {token}, "username": {"writer"}, "password": {testPassword}}, true), 401)
	c.expect(c.request("POST", "/admin/login", url.Values{"csrf": {token}, "username": {"editor"}, "password": {"new synthetic password"}}, true), 303)
}

func TestAutomaticSlugsAndContentLanguage(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	for _, kind := range []string{"post", "page"} {
		w := c.request("GET", "/admin/content/new?kind="+kind, nil, false)
		c.expect(w, 200)
		if !strings.Contains(w.Body.String(), `name="language"`) {
			t.Fatal("language input is missing")
		}
	}
	w := c.request("POST", "/admin/content", url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {"Admin"}, "date": {"2026-01-01T00:00:00"}}, true)
	c.expect(w, 303)
	first, e := c.s.Revision(1)
	if e != nil || first.Slug != "admin-page" || first.Language != "en" {
		t.Fatal(first, e)
	}
	w = c.request("POST", "/admin/content", url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {"Admin"}, "slug": {"admin-page"}, "slug_auto": {"1"}, "date": {"2026-01-01T00:00:00"}}, true)
	c.expect(w, 303)
	second, e := c.s.Revision(2)
	if e != nil || second.Slug != "admin-page-2" {
		t.Fatal(second, e)
	}
	// Editing imported content preserves its language even without a form field.
	_, rev, e := c.s.Save(0, store.Input{Kind: "post", Title: "Imported", Slug: "imported", Language: "ko", Date: "2026-01-01T00:00:00Z"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	form := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"Edited"}, "slug": {"imported"}, "date": {"2026-01-01T00:00:00"}, "baseline": {fmt.Sprint(rev)}}
	c.expect(c.request("POST", "/admin/content/3", form, true), 303)
	updated, e := c.s.Revision(rev + 1)
	if e != nil || updated.Language != "ko" {
		t.Fatal(updated, e)
	}
}

func TestAutomaticSlugTracksDraftTitleAndKeepsPublishedPagePath(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	form := url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {"First title"}, "slug_auto": {"1"}, "date": {"2026-01-01T00:00:00"}}
	c.expect(c.request("POST", "/admin/content", form, true), 303)
	form.Set("baseline", "1")
	form.Set("title", "Second title")
	c.expect(c.request("POST", "/admin/content/1", form, true), 303)
	draft, e := c.s.Revision(2)
	if e != nil || draft.Slug != "second-title" {
		t.Fatal(draft, e)
	}
	c.expect(c.request("POST", "/admin/content/1/publish", url.Values{"csrf": {csrf}, "revision": {"2"}}, true), 303)
	form.Set("baseline", "2")
	form.Set("title", "Third title")
	c.expect(c.request("POST", "/admin/content/1", form, true), 303)
	updated, e := c.s.Revision(3)
	if e != nil || updated.Slug != "second-title" {
		t.Fatal(updated, e)
	}
}
func TestPublicationIsolation(t *testing.T) {
	c := setup(t)
	other := setup(t)
	c.expect(c.request("POST", "/admin/content", url.Values{}, true), 401)
	c.expect(c.request("GET", "/private/ezink.db", nil, false), 404)
	csrf := c.login()
	c.expect(c.request("POST", "/admin/content", url.Values{}, true), 403)
	c.expect(c.request("POST", "/admin/content", url.Values{"csrf": {csrf}}, false), 403)
	form := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"First"}, "slug": {"first"}, "body": {"Published marker A"}, "date": {"2026-01-02T03:04:05"}, "language": {"en"}, "baseline": {"0"}}
	w := c.request("POST", "/admin/content", form, true)
	c.expect(w, 303)
	loc := w.Header().Get("Location")
	if loc != "/admin/content/1" {
		t.Fatal(loc)
	}
	c.expect(c.request("POST", loc+"/publish", url.Values{"csrf": {csrf}, "revision": {"1"}}, true), 303)
	w = c.request("GET", "/archives/1", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Published marker A") {
		t.Fatal("missing A")
	}
	form.Set("body", "Private marker B")
	form.Set("baseline", "1")
	c.expect(c.request("POST", loc, form, true), 303)
	c.expect(c.request("POST", loc, form, true), 409)
	w = c.request("GET", "/", nil, false)
	c.expect(w, 200)
	if strings.Contains(w.Body.String(), "Private marker B") || !strings.Contains(w.Body.String(), "Published marker A") {
		t.Fatal("draft leaked")
	}
	w = c.request("GET", "/admin/preview?id=1", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Private marker B") {
		t.Fatal("preview missing B")
	}
	if e := c.p.Recover(); e != nil {
		t.Fatal(e)
	}
	w = c.request("GET", "/archives/1", nil, false)
	c.expect(w, 200)
	if strings.Contains(w.Body.String(), "Private marker B") {
		t.Fatal("restart leaked draft")
	}
	c.expect(c.request("POST", loc+"/publish", url.Values{"csrf": {csrf}, "revision": {"2"}}, true), 303)
	w = c.request("GET", "/archives/1", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Private marker B") {
		t.Fatal("B not published")
	}
	if e := c.s.SaveSite(store.Site{Title: "Broken", Theme: "missing", Timezone: "UTC"}); e != nil {
		t.Fatal(e)
	}
	if _, e := c.p.Build(publish.Change{Site: true}); e == nil {
		t.Fatal("broken theme accepted")
	}
	w = c.request("GET", "/archives/1", nil, false)
	c.expect(w, 200)
	if !strings.Contains(w.Body.String(), "Private marker B") {
		t.Fatal("failed build damaged site")
	}
	w = other.request("GET", "/", nil, false)
	other.expect(w, 200)
	if strings.Contains(w.Body.String(), "marker") {
		t.Fatal("instances mixed")
	}
	c.expect(c.request("POST", loc+"/withdraw", url.Values{"csrf": {csrf}}, true), 303)
	c.expect(c.request("GET", "/archives/1", nil, false), 404)
	c.expect(c.request("POST", "/admin/logout", url.Values{"csrf": {csrf}}, true), 303)
	c.expect(c.request("GET", "/admin/preview?id=1", nil, false), 303)
}
func TestExpiredSessionAndStatic(t *testing.T) {
	c := setup(t)
	c.login()
	if _, e := c.s.DB.Exec("UPDATE sessions SET expires=?", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)); e != nil {
		t.Fatal(e)
	}
	c.expect(c.request("POST", "/admin/logout", url.Values{"csrf": {"x"}}, true), 401)
	for _, path := range []string{"/", "/feed", "/sitemap.xml", "/wp-sitemap.xml"} {
		w := c.request("HEAD", path, nil, false)
		c.expect(w, 200)
		if w.Body.Len() != 0 {
			t.Fatalf("HEAD body %s", path)
		}
	}
	c.expect(c.request("GET", "/current/manifest.json", nil, false), 404)
	c.expect(c.request("GET", "/../private/ezink.db", nil, false), 400)
}
func TestConcurrentBaselineAndMediaSafety(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	form := url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {"About"}, "slug": {"about"}, "body": {"<script>alert(1)</script> [bad](javascript:alert(1))"}, "date": {"2026-01-01T00:00:00"}, "language": {"ko"}}
	c.expect(c.request("POST", "/admin/content", form, true), 303)
	w := c.request("GET", "/admin/preview?id=1", nil, false)
	c.expect(w, 200)
	if strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Body.String(), "javascript:") {
		t.Fatal("unsafe preview")
	}
	c.expect(c.request("POST", "/admin/content/1/publish", url.Values{"csrf": {csrf}, "revision": {"1"}}, true), 303)
	c.expect(c.request("GET", "/about", nil, false), 200)
	w = c.request("GET", "/about/", nil, false)
	c.expect(w, 308)
	var x map[string]string
	w = c.request("GET", "/healthz", nil, false)
	c.expect(w, 200)
	if e := json.Unmarshal(w.Body.Bytes(), &x); e != nil || x["status"] != "ok" {
		t.Fatal(fmt.Sprint(x, e))
	}
	if _, e := os.Stat(filepath.Join(c.s.Dir, "current")); e != nil {
		t.Fatal(e)
	}
}

func TestCategoriesMediaAndHistory(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	c.expect(c.request("POST", "/admin/categories", url.Values{"csrf": {csrf}, "name": {"Updates"}, "slug": {"updates"}}, true), 303)
	form := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"中文 English 한국어"}, "slug": {"languages"}, "body": {"# Heading\n\n- item\n- [link](https://example.org)\n\n```go\ncode\n```"}, "date": {"2026-01-01T00:00:00"}, "category": {"1"}}
	c.expect(c.request("POST", "/admin/content", form, true), 303)
	c.expect(c.request("POST", "/admin/content/1/publish", url.Values{"csrf": {csrf}, "revision": {"1"}}, true), 303)
	c.expect(c.request("GET", "/archives/category/updates", nil, false), 200)
	form.Set("baseline", "1")
	form.Set("body", "Changed")
	c.expect(c.request("POST", "/admin/content/1", form, true), 303)
	c.expect(c.request("POST", "/admin/content/1/restore", url.Values{"csrf": {csrf}, "revision": {"1"}, "baseline": {"2"}}, true), 303)
	rev, e := c.s.Revision(3)
	if e != nil || !strings.Contains(rev.Body, "Heading") {
		t.Fatal(e)
	}
	var b bytes.Buffer
	if e = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	m, e := media.Upload(c.s, "synthetic.png", &b)
	if e != nil {
		t.Fatal(e)
	}
	form.Set("baseline", "3")
	form.Set("body", "![sample](media:"+m.ID+")")
	c.expect(c.request("POST", "/admin/content/1", form, true), 303)
	vs, e := c.s.Variants(m.ID)
	if e != nil {
		t.Fatal(e)
	}
	v, e := media.Select(vs, "body", 16000)
	if e != nil {
		t.Fatal(e)
	}
	c.expect(c.request("GET", "/media/"+media.VariantName(v), nil, false), 404)
	c.expect(c.request("GET", "/admin/media/"+m.ID, nil, false), 200)
	c.expect(c.request("GET", "/admin/media/"+m.ID+"/thumbnail", nil, false), 200)
	c.expect(c.request("POST", "/admin/media/"+m.ID+"/delete", url.Values{"csrf": {csrf}}, true), 409)
	c.expect(c.request("POST", "/admin/content/1/publish", url.Values{"csrf": {csrf}, "revision": {"4"}}, true), 303)
	c.expect(c.request("GET", "/media/"+media.VariantName(v), nil, false), 200)
	c.expect(c.request("POST", "/admin/content/1/withdraw", url.Values{"csrf": {csrf}}, true), 303)
	c.expect(c.request("GET", "/media/"+media.VariantName(v), nil, false), 404)
	if _, e = media.Upload(c.s, "fake.png", strings.NewReader("<svg/>")); e == nil {
		t.Fatal("accepted fake image")
	}
	if _, e = media.Upload(c.s, "../bad.png", strings.NewReader("bad")); e == nil {
		t.Fatal("accepted traversal")
	}
}

func TestMediaDeletionShowsUsage(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	upload := func(name string) store.Media {
		t.Helper()
		m, err := media.Upload(c.s, name, bytes.NewReader(pngData.Bytes()))
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	unused := upload("unused.png")
	used := upload("used.png")
	imported := upload("imported.png")
	if err := c.s.MapSourceMedia("test", "1", imported.Digest, imported.ID); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {"Example"}, "slug": {"example"}, "body": {"![sample](media:" + used.ID + ")"}, "date": {"2026-01-01T00:00:00"}}
	c.expect(c.request("POST", "/admin/content", form, true), 303)
	form.Set("baseline", "1")
	form.Set("body", "Image removed from the current revision.")
	c.expect(c.request("POST", "/admin/content/1", form, true), 303)

	w := c.request("GET", "/admin/media", nil, false)
	c.expect(w, 200)
	cards := regexp.MustCompile(`(?s)<article class="media-card">.*?</article>`).FindAllString(w.Body.String(), -1)
	cardFor := func(id string) string {
		t.Helper()
		for _, card := range cards {
			if strings.Contains(card, "/admin/media/"+id+"/") {
				return card
			}
		}
		t.Fatalf("missing card for %s", id)
		return ""
	}
	if card := cardFor(unused.ID); !strings.Contains(card, "Unused in revisions") || !strings.Contains(card, "Delete image") {
		t.Fatal("unused image should be deletable")
	}
	if card := cardFor(used.ID); !strings.Contains(card, "Referenced in revisions") || !strings.Contains(card, "View references") || strings.Contains(card, "Delete image") {
		t.Fatal("historically referenced image should show references without a delete button")
	}
	if card := cardFor(imported.ID); !strings.Contains(card, "Linked to an import") || strings.Contains(card, "Delete image") {
		t.Fatal("imported image should not be deletable")
	}
	deleteImage := func(id string) *httptest.ResponseRecorder {
		return c.request("POST", "/admin/media/"+id+"/delete", url.Values{"csrf": {csrf}}, true)
	}
	c.expect(deleteImage(used.ID), 409)
	c.expect(deleteImage(imported.ID), 409)
	c.expect(deleteImage(unused.ID), 303)
	if _, err := c.s.Media(unused.ID); err == nil {
		t.Fatal("unused image was not deleted")
	}
}

func TestPublishLinkedPagesTogether(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	for _, x := range []struct{ slug, body string }{{"one", "[Two](/two)"}, {"two", "[One](/one)"}} {
		form := url.Values{"csrf": {csrf}, "kind": {"page"}, "title": {x.slug}, "slug": {x.slug}, "body": {x.body}, "date": {"2026-01-01T00:00:00"}}
		c.expect(c.request("POST", "/admin/content", form, true), 303)
	}
	c.expect(c.request("POST", "/admin/content/1/publish", url.Values{"csrf": {csrf}, "revision": {"1"}}, true), 400)
	c.expect(c.request("GET", "/one", nil, false), 404)
	c.expect(c.request("POST", "/admin/publish", url.Values{"csrf": {csrf}, "revision": {"1:1", "2:2"}}, true), 303)
	c.expect(c.request("GET", "/one", nil, false), 200)
	c.expect(c.request("GET", "/two", nil, false), 200)
}

func TestDashboardContentTabs(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	for _, x := range []struct{ kind, title, slug string }{
		{"post", "Example post", "example-post"},
		{"page", "Example page", "example-page"},
	} {
		form := url.Values{"csrf": {csrf}, "kind": {x.kind}, "title": {x.title}, "slug": {x.slug}, "body": {"Body"}, "date": {"2026-01-01T00:00:00"}}
		c.expect(c.request("POST", "/admin/content", form, true), 303)
	}
	for _, tc := range []struct {
		query, active string
		post, page    bool
	}{
		{"", "post", true, false},
		{"?kind=page", "page", false, true},
		{"?kind=all", "all", true, true},
		{"?kind=unknown", "post", true, false},
	} {
		w := c.request("GET", "/admin/"+tc.query, nil, false)
		c.expect(w, 200)
		html := w.Body.String()
		if strings.Contains(html, ">Example post</a>") != tc.post || strings.Contains(html, ">Example page</a>") != tc.page {
			t.Errorf("unexpected content for %q", tc.query)
		}
		if strings.Contains(html, "<td>Post</td>") != tc.post || strings.Contains(html, "<td>Page</td>") != tc.page {
			t.Errorf("unexpected type labels for %q", tc.query)
		}
		if !strings.Contains(html, `href="/admin/?kind=`+tc.active+`" aria-current="page"`) {
			t.Errorf("missing active tab for %q", tc.query)
		}
	}
	w := c.request("POST", "/admin/publish", url.Values{"csrf": {csrf}, "kind": {"page"}, "revision": {"2:2"}}, true)
	c.expect(w, 303)
	if got := w.Header().Get("Location"); got != "/admin/?kind=page" {
		t.Errorf("unexpected redirect %q", got)
	}
}
