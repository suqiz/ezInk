package web_test

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"ezink/internal/store"
)

func TestAdminCacheBoundary(t *testing.T) {
	c := setup(t)
	c.login()
	login := c.request("GET", "/admin/login", nil, false)
	c.expect(login, 200)
	if login.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("login cached")
	}
	editor := c.request("GET", "/admin/content/new?kind=post", nil, false)
	c.expect(editor, 200)
	pattern := regexp.MustCompile(`/admin/static/[a-f0-9]{64}/[a-z]+\.(?:js|css)`)
	assets := pattern.FindAllString(editor.Body.String(), -1)
	if len(assets) != 6 {
		t.Fatal(assets)
	}
	for _, asset := range assets {
		w := c.request("GET", asset, nil, false)
		c.expect(w, 200)
		if w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatal(asset)
		}
		r := httptest.NewRequest(http.MethodGet, c.cfg.BaseURL+asset, nil)
		r.Header.Set("If-None-Match", w.Header().Get("ETag"))
		conditional := httptest.NewRecorder()
		c.h.ServeHTTP(conditional, r)
		c.expect(conditional, 304)
	}
	c.expect(c.request("GET", "/admin/static/invalid/editor.js", nil, false), 404)
	old := c.request("GET", "/admin/editor.js", nil, false)
	if old.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("unversioned asset cached")
	}
}

func TestStaticCompression(t *testing.T) {
	c := setup(t)
	home := c.request("GET", "/", nil, false)
	css := regexp.MustCompile(`/assets/[a-f0-9]{64}/style\.css`).FindString(home.Body.String())
	if css == "" {
		t.Fatal("missing theme stylesheet")
	}
	for _, path := range []string{css, "/admin/codemirror.js"} {
		request := func(method, encoding, etag, span string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(method, c.cfg.BaseURL+path, nil)
			r.Header.Set("Accept-Encoding", encoding)
			if etag != "" {
				r.Header.Set("If-None-Match", etag)
			}
			if span != "" {
				r.Header.Set("Range", span)
			}
			w := httptest.NewRecorder()
			c.h.ServeHTTP(w, r)
			return w
		}
		raw := request("GET", "br, gzip;q=0", "", "")
		c.expect(raw, 200)
		gz := request("GET", "br, GZIP;q=0.8", raw.Header().Get("ETag"), "")
		c.expect(gz, 200)
		if raw.Header().Get("Content-Encoding") != "" || gz.Header().Get("Content-Encoding") != "gzip" ||
			raw.Header().Get("Vary") != "Accept-Encoding" || gz.Header().Get("Vary") != "Accept-Encoding" ||
			gz.Body.Len() >= raw.Body.Len() || gz.Header().Get("ETag") == raw.Header().Get("ETag") {
			t.Fatal(path, raw.Header(), gz.Header())
		}
		reader, err := gzip.NewReader(gz.Body)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || !bytes.Equal(decoded, raw.Body.Bytes()) {
			t.Fatal(path, "compressed representation changed the asset", err)
		}
		c.expect(request("GET", "gzip", gz.Header().Get("ETag"), ""), 304)
		head := request("HEAD", "gzip", "", "")
		c.expect(head, 200)
		if head.Body.Len() != 0 || head.Header().Get("Content-Length") != gz.Header().Get("Content-Length") {
			t.Fatal(path, "inconsistent HEAD")
		}
		part := request("GET", "gzip", "", "bytes=0-9")
		c.expect(part, 206)
		if part.Header().Get("Content-Encoding") != "" || !bytes.Equal(part.Body.Bytes(), decoded[:10]) {
			t.Fatal(path, "invalid byte range")
		}
	}
}

func TestSiteDatesAndTrash(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	site, e := c.s.Site(false)
	if e != nil {
		t.Fatal(e)
	}
	site.Timezone = "America/New_York"
	if e = c.s.SaveSite(site); e != nil {
		t.Fatal(e)
	}
	f := url.Values{"csrf": {csrf}, "kind": {"post"}, "title": {"Notes"}, "slug": {"notes"}, "zone": {site.Timezone}, "date": {"2026-03-08T02:30:00"}}
	c.expect(c.request("POST", "/admin/content", f, true), 400)
	f.Set("date", "2026-11-01T01:30:45")
	c.expect(c.request("POST", "/admin/content", f, true), 303)
	rev, e := c.s.Revision(1)
	if e != nil || rev.Date != "2026-11-01T05:30:45Z" {
		t.Fatal(rev, e)
	}
	f.Set("baseline", "1")
	c.expect(c.request("POST", "/admin/content/1", f, true), 303)
	if got, e := c.s.History(1); e != nil || len(got) != 1 {
		t.Fatal(got, e)
	}
	c.expect(c.request("POST", "/admin/content/1/trash", f, true), 303)
	f.Set("baseline", "0")
	c.expect(c.request("POST", "/admin/content", f, true), 303)
	f.Set("baseline", "1")
	c.expect(c.request("POST", "/admin/trash/1/restore", f, true), 400)
	if e = c.s.Trash(2); e != nil {
		t.Fatal(e)
	}
	c.expect(c.request("POST", "/admin/trash/1/restore", f, true), 303)
	item, e := c.s.Content(1)
	if e != nil || item.Published != 0 || item.Current != 1 {
		t.Fatal(item, e)
	}
}

func TestDashboardPaging(t *testing.T) {
	c := setup(t)
	c.login()
	for i := 0; i < 30; i++ {
		_, _, e := c.s.Save(0, store.Input{Kind: "post", Title: fmt.Sprintf("Notebook %02d", i), Body: "PRIVATE BODY", Date: "2025-12-31T18:00:00Z"}, 0)
		if e != nil {
			t.Fatal(e)
		}
	}
	for _, q := range []string{"?status=Draft", "?status=Draft&page=2", "?q=notebook+09", "?status=Published"} {
		w := c.request("GET", "/admin/"+q, nil, false)
		c.expect(w, 200)
		body := w.Body.String()
		want := map[string]int{"?status=Draft": 20, "?status=Draft&page=2": 10, "?q=notebook+09": 1, "?status=Published": 0}[q]
		if strings.Count(body, `name="revision"`) != want || strings.Contains(body, "PRIVATE BODY") {
			t.Fatal(q)
		}
	}
}
