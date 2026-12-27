package publish

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ezink/internal/config"
	"ezink/internal/media"
	"ezink/internal/store"
)

func TestHomepageShowsTextExcerptOnly(t *testing.T) {
	p := fixture(t)
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		t.Fatal(err)
	}
	img, err := media.Upload(p.Store, "sample.png", &imageData)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("![hidden image](media:%s)\n\n开头正文 &amp; **重点**\n\n%s\n\n末尾标记", img.ID, strings.Repeat("后续内容", 60))
	id, rev, err := p.Store.Save(0, store.Input{Kind: "post", Title: "文章", Slug: "sample", Body: body, Date: "2026-01-01T00:00:00Z"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	m, err := p.Build(Change{ContentID: id, Revision: rev})
	if err != nil {
		t.Fatal(err)
	}
	c, err := p.Store.Content(id)
	if err != nil {
		t.Fatal(err)
	}
	read := func(file string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(p.Dir, "releases", m.ID, "public", file))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	home := read("index.html")
	if !strings.Contains(home, "开头正文 &amp; 重点") || !strings.Contains(home, "…") || strings.Contains(home, "末尾标记") || strings.Contains(home, "<img") || strings.Contains(home, "hidden image") {
		t.Fatal("homepage must contain a truncated text excerpt without images")
	}
	single := read(fmt.Sprintf("archives/%d.html", c.PublicID))
	if !strings.Contains(single, "<img") || !strings.Contains(single, "末尾标记") {
		t.Fatal("article page must retain the full content and image")
	}
	for _, property := range []string{
		`itemtype="https://schema.org/Article"`, `itemprop="headline"`,
		`itemprop="datePublished"`, `itemprop="articleBody"`,
		`itemprop="mainEntityOfPage"`, `itemprop="image"`,
	} {
		if !strings.Contains(single, property) {
			t.Fatalf("article missing structured data %s", property)
		}
	}
}

func fixture(t *testing.T) *Publisher {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "site")
	if e := os.MkdirAll(filepath.Join(dir, "private"), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(dir, "private", "ezink.db"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.Close() })
	if e = s.Initialize("test", "synthetic"); e != nil {
		t.Fatal(e)
	}
	p := &Publisher{Store: s, Dir: dir, BaseURL: config.Default().BaseURL}
	if _, e = p.Build(Change{}); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestPaginationAndDeterminism(t *testing.T) {
	p := fixture(t)
	m, _, e := p.Current()
	if e != nil {
		t.Fatal(e)
	}
	if _, ok := m.Routes["/"]; !ok {
		t.Fatal("empty homepage missing")
	}
	for i := 1; i <= 11; i++ {
		in := store.Input{Kind: "post", Title: fmt.Sprintf("Title < %02d", i), Slug: fmt.Sprintf("post-%d", i), Body: "中文 English 한국어\n\n```go\nfmt.Println(1)\n```", Language: "en", Date: "2026-01-01T16:30:00Z"}
		id, rev, e := p.Store.Save(0, in, 0)
		if e != nil {
			t.Fatal(e)
		}
		m, e = p.Build(Change{ContentID: id, Revision: rev})
		if e != nil {
			t.Fatal(e)
		}
		_, has := m.Routes["/page/2"]
		if has != (i > 10) {
			t.Fatalf("pagination at %d", i)
		}
		if i == 1 || i == 10 || i == 11 {
			data, e := os.ReadFile(filepath.Join(p.Dir, "releases", m.ID, "public", "index.html"))
			if e != nil {
				t.Fatal(e)
			}
			text := string(data)
			if strings.Contains(text, "Title <") || !strings.Contains(text, "January 2, 2026") {
				t.Fatal("escaping or timezone failed")
			}
			if i == 11 && strings.Index(text, "Title &lt; 11") > strings.Index(text, "Title &lt; 10") {
				t.Fatal("unstable ordering")
			}
		}
	}
	next, e := p.Build(Change{})
	if e != nil {
		t.Fatal(e)
	}
	for name, digest := range m.Files {
		if next.Files[name] != digest {
			t.Fatalf("non-deterministic file %s", name)
		}
	}
	if len(next.Files) != len(m.Files) {
		t.Fatal("file count differs")
	}
}
func TestFailureRecoveryAndRollback(t *testing.T) {
	p := fixture(t)
	old, _, e := p.Current()
	if e != nil {
		t.Fatal(e)
	}
	id, rev, e := p.Store.Save(0, store.Input{Kind: "post", Title: "A", Slug: "a", Body: "private until published", Date: "2026-01-01T00:00:00Z"}, 0)
	if e != nil {
		t.Fatal(e)
	}
	injected := errors.New("simulated failure")
	for _, phase := range []string{"write", "before-switch"} {
		p.failpoint = func(s string) error {
			if s == phase {
				return injected
			}
			return nil
		}
		if _, e = p.Build(Change{ContentID: id, Revision: rev}); !errors.Is(e, injected) {
			t.Fatalf("%s: %v", phase, e)
		}
		cur, _, e := p.Current()
		if e != nil || cur.ID != old.ID {
			t.Fatalf("%s changed current", phase)
		}
	}
	p.failpoint = func(s string) error {
		if s == "after-switch" {
			return injected
		}
		return nil
	}
	if _, e = p.Build(Change{ContentID: id, Revision: rev}); !errors.Is(e, injected) {
		t.Fatal(e)
	}
	c, e := p.Store.Content(id)
	if e != nil || c.Published != 0 {
		t.Fatal("database changed before recovery")
	}
	p.failpoint = nil
	if err := p.Rollback(old.ID); err == nil {
		t.Fatal("rollback replaced an unreconciled switch")
	}
	if _, err := p.Build(Change{}); err == nil {
		t.Fatal("a build overwrote an unreconciled switch")
	}
	if e = p.Recover(); e != nil {
		t.Fatal(e)
	}
	c, e = p.Store.Content(id)
	if e != nil || c.Published != rev {
		t.Fatal("reconciliation failed")
	}
	cur, _, e := p.Current()
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Rollback(old.ID); e != nil {
		t.Fatal(e)
	}
	c, e = p.Store.Content(id)
	if e != nil || c.Published != 0 {
		t.Fatal("rollback failed")
	}
	if e = p.Rollback(cur.ID); e != nil {
		t.Fatal(e)
	}
	c, e = p.Store.Content(id)
	if e != nil || c.Published != rev {
		t.Fatal("roll forward failed")
	}
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	if _, e = p.Build(Change{}); e == nil {
		t.Fatal("concurrent build accepted")
	}
}
func TestThemeAndRouteProtection(t *testing.T) {
	p := fixture(t)
	site, e := p.Store.Site(false)
	if e != nil {
		t.Fatal(e)
	}
	site.Theme = "broken"
	if e = p.Store.SaveSite(site); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Build(Change{Site: true}); e == nil {
		t.Fatal("missing theme accepted")
	}
	for _, slug := range []string{"admin", "archives", "../secret", "feed", "a/b"} {
		_, _, e = p.Store.Save(0, store.Input{Kind: "page", Title: "Page", Slug: slug, Date: "2026-01-01T00:00:00Z"}, 0)
		if e == nil {
			t.Fatalf("accepted %s", slug)
		}
	}
	for _, f := range []string{".", "..", "../private", "/etc/passwd", "a\\b"} {
		if safeFile(f) {
			t.Fatalf("unsafe %q", f)
		}
	}
}

func TestCrashHelper(t *testing.T) {
	if os.Getenv("EZINK_CRASH_HELPER") != "1" {
		return
	}
	dir := os.Getenv("EZINK_CRASH_DIR")
	phase := os.Getenv("EZINK_CRASH_PHASE")
	s, e := store.Open(dir)
	if e != nil {
		os.Exit(90)
	}
	p := Publisher{Store: s, Dir: dir, BaseURL: config.Default().BaseURL}
	p.failpoint = func(at string) error {
		if at == phase {
			os.Exit(91)
		}
		return nil
	}
	_, _ = p.Build(Change{ContentID: 1, Revision: 1})
	os.Exit(92)
}
func TestProcessCrashRecovery(t *testing.T) {
	for _, phase := range []string{"before-switch", "after-switch"} {
		t.Run(phase, func(t *testing.T) {
			p := fixture(t)
			old, _, e := p.Current()
			if e != nil {
				t.Fatal(e)
			}
			_, _, e = p.Store.Save(0, store.Input{Kind: "post", Title: "Sample", Slug: "sample", Body: "Synthetic content", Date: "2026-01-01T00:00:00Z"}, 0)
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestCrashHelper$")
			cmd.Env = append(os.Environ(), "EZINK_CRASH_HELPER=1", "EZINK_CRASH_DIR="+p.Dir, "EZINK_CRASH_PHASE="+phase)
			e = cmd.Run()
			var exit *exec.ExitError
			if !errors.As(e, &exit) || exit.ExitCode() != 91 {
				t.Fatalf("unexpected helper exit: %v", e)
			}
			if e = p.Recover(); e != nil {
				t.Fatal(e)
			}
			c, e := p.Store.Content(1)
			if e != nil {
				t.Fatal(e)
			}
			cur, _, e := p.Current()
			if e != nil {
				t.Fatal(e)
			}
			if phase == "before-switch" && (c.Published != 0 || cur.ID != old.ID) {
				t.Fatal("unexpected pre-switch state")
			}
			if phase == "after-switch" && (c.Published != 1 || cur.ID == old.ID) {
				t.Fatal("unexpected post-switch state")
			}
		})
	}
}
