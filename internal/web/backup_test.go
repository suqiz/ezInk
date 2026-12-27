package web_test

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezink/internal/config"
	"ezink/internal/publish"
	"ezink/internal/store"
	"ezink/internal/web"
)

func (c *client) uploadBackup(data []byte, csrf, confirm string) *httptest.ResponseRecorder {
	c.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	form.WriteField("csrf", csrf)
	form.WriteField("confirm", confirm)
	part, err := form.CreateFormFile("archive", "site.tar.gz")
	if err != nil {
		c.t.Fatal(err)
	}
	part.Write(data)
	form.Close()
	req := httptest.NewRequest("POST", c.cfg.BaseURL+"/admin/backup/import", &body)
	req.Header.Set("Origin", c.cfg.BaseURL)
	req.Header.Set("Content-Type", form.FormDataContentType())
	for _, cookie := range c.cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, req)
	return w
}

func TestSiteTransfer(t *testing.T) {
	src, dst := setup(t), setup(t)
	token := src.login()
	page := src.request("GET", "/admin/backup", nil, false)
	src.expect(page, 200)
	if !strings.Contains(page.Body.String(), `action="/admin/backup/import"`) {
		t.Fatal("missing restore form")
	}
	input := store.Input{Kind: "post", Title: "Migrated post", Slug: "example", Body: "Live body", Date: "2026-01-01T00:00:00Z"}
	id, rev, err := src.s.Save(0, input, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = src.p.Build(publish.Change{ContentID: id, Revision: rev}); err != nil {
		t.Fatal(err)
	}
	input.Body = "Private changes"
	input.Baseline = rev
	_, draft, err := src.s.Save(id, input, 0)
	if err != nil {
		t.Fatal(err)
	}
	src.expect(src.request("POST", "/admin/backup/export", url.Values{"csrf": {"bad"}}, true), 403)
	out := src.request("POST", "/admin/backup/export", url.Values{"csrf": {token}}, true)
	src.expect(out, 200)
	if !strings.Contains(out.Header().Get("Content-Disposition"), ".tar.gz") {
		t.Fatal("missing download")
	}
	src.expect(src.request("GET", "/admin/", nil, false), 200)
	data := out.Body.Bytes()

	dst.cfg = config.Config{Addr: "127.0.0.1:19081", Mode: "production", BaseURL: "https://new.example.org"}
	if err = os.Remove(filepath.Join(dst.s.Dir, "config.toml")); err != nil {
		t.Fatal(err)
	}
	if err = config.Write(dst.s.Dir, dst.cfg); err != nil {
		t.Fatal(err)
	}
	dst.p.BaseURL = dst.cfg.BaseURL
	app, err := web.New(dst.s, dst.p, dst.cfg)
	if err != nil {
		t.Fatal(err)
	}
	dst.h = app.Handler()
	dst.expect(dst.uploadBackup(data, token, "replace"), 401)
	key := dst.login()
	dst.expect(dst.uploadBackup(data, "bad", "replace"), 403)
	dst.expect(dst.uploadBackup(data, key, ""), 400)
	dst.expect(dst.uploadBackup(data[:len(data)-10], key, "replace"), 400)
	dst.expect(dst.request("GET", "/healthz/ready", nil, false), 200)
	if _, err = dst.s.Revision(draft); err == nil {
		t.Fatal("damaged upload changed site")
	}
	result := dst.uploadBackup(data, key, "replace")
	dst.expect(result, 303)
	if result.Header().Get("Location") != "/admin/login?restored=1" {
		t.Fatal("missing login redirect")
	}
	dst.expect(dst.request("GET", "/admin/", nil, false), 303)
	dst.cookies = src.cookies
	dst.expect(dst.request("GET", "/admin/", nil, false), 303)
	dst.login()
	dst.expect(dst.request("GET", "/healthz/ready", nil, false), 200)
	home := dst.request("GET", "/", nil, false).Body.String()
	if !strings.Contains(home, "Migrated post") || strings.Contains(home, input.Body) {
		t.Fatal(home)
	}
	if xml := dst.request("GET", "/sitemap.xml", nil, false).Body.String(); !strings.Contains(xml, dst.cfg.BaseURL) {
		t.Fatal(xml)
	}
	if cfg, err := config.Load(dst.s.Dir); err != nil || cfg != dst.cfg {
		t.Fatal(cfg, err)
	}
	if r, err := dst.s.Revision(draft); err != nil || r.Body != input.Body {
		t.Fatal(r, err)
	}
	saved, _ := filepath.Glob(filepath.Join(dst.s.Dir, "backups", "pre-restore-*", "old"))
	if len(saved) != 1 {
		t.Fatal(saved)
	}
	old, err := store.Open(saved[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err = old.Revision(draft); err == nil {
		t.Fatal("incorrect rollback copy")
	}
	if err = dst.s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(dst.s.Dir)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	p := publish.Publisher{Dir: dst.s.Dir, Store: reopened, BaseURL: dst.cfg.BaseURL}
	if err = p.Recover(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = p.Current(); err != nil {
		t.Fatal(err)
	}
}

func TestAdminLabelCase(t *testing.T) {
	c := setup(t)
	c.login()
	for path, labels := range map[string][]string{
		"/admin/backup":                {"<h1>Backup &amp; Restore</h1>", "Download Full Backup", "Restore from Backup", "Backup archive (.tar.gz)"},
		"/admin/content/new?kind=post": {"<title>New Post · ezInk", "Save Draft", "New draft", "Body Preview", `aria-label="Edit Link"`},
		"/admin/content/new?kind=page": {"<title>New Page · ezInk", "Content Settings", "Page path"},
		"/admin/settings":              {"Site Settings", "Site title", "Save &amp; Publish", "Full content"},
	} {
		w := c.request("GET", path, nil, false)
		c.expect(w, 200)
		for _, label := range labels {
			if !strings.Contains(w.Body.String(), label) {
				t.Errorf("%s missing %q", path, label)
			}
		}
	}
}
