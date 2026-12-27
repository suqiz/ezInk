package web_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"ezink/internal/publish"
	"ezink/internal/store"
)

func TestSettingsPreviewAndPublish(t *testing.T) {
	c := setup(t)
	csrf := c.login()
	revisions := map[int64]int64{}
	for i := 1; i <= 12; i++ {
		input := store.Input{Kind: "post", Title: fmt.Sprintf("Entry %d", i), Body: "[About](/about#intro)", Date: fmt.Sprintf("2026-01-%02dT00:00:00Z", i)}
		if i == 12 {
			input.Kind = "page"
			input.Slug = "about"
			input.Title = "About me"
		}
		id, rev, err := c.s.Save(0, input, 0)
		if err != nil {
			t.Fatal(err)
		}
		revisions[id] = rev
	}
	if _, err := c.p.Build(publish.Change{Revisions: revisions}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.s.Save(0, store.Input{Kind: "post", Title: "Secret draft", Date: "2026-02-01T00:00:00Z", Body: "Private"}, 0); err != nil {
		t.Fatal(err)
	}
	f := url.Values{"csrf": {csrf}, "title": {"Preview title"}, "timezone": {"UTC"}, "theme": {"default"}, "feed_limit": {"3"}, "feed_mode": {"summary"}, "navigation": {"About | " + c.cfg.BaseURL + "/about\nAway | https://example.org/"}}
	c.expect(c.request("POST", "/admin/settings", f, true), 303)
	for path, want := range map[string]string{"/": "path=%2Fpage%2F2", "/page/2": "Entry 1", "/archives": "Entry 11", "/about": "About me", "/missing": "Page not found"} {
		w := c.request("GET", "/admin/theme-preview?path="+url.QueryEscape(path), nil, false)
		c.expect(w, 200)
		body := w.Body.String()
		if !strings.Contains(body, want) || !strings.Contains(body, "Preview title") || strings.Contains(body, "Secret draft") || strings.Contains(body, `href="https://example.org/`) || !strings.Contains(body, "/admin/theme-preview?path=%2Fabout") {
			t.Fatalf("bad preview for %s: %s", path, body)
		}
	}
	if strings.Contains(c.request("GET", "/", nil, false).Body.String(), "Preview title") {
		t.Fatal("preview went live")
	}
	f.Set("title", "Current form")
	c.expect(c.request("POST", "/admin/settings/publish", f, true), 303)
	home := c.request("GET", "/", nil, false).Body.String()
	if !strings.Contains(home, "Current form") || strings.Count(home, `class="entry listing`) != 10 || strings.Contains(home, "Secret draft") || strings.Contains(home, "site-logo") {
		t.Fatal(home)
	}
	if feed := c.request("GET", "/feed", nil, false).Body.String(); strings.Count(feed, "<item>") != 3 {
		t.Fatal(feed)
	}

	if (store.Site{}).HomePageSize() != 10 || store.DefaultSite().HomePageSize() != 10 {
		t.Fatal("legacy and new sites must default to ten")
	}
	for _, bad := range []string{"", "0", "-1", "1.5", "1001"} {
		f.Set("home_posts_per_page", bad)
		c.expect(c.request("POST", "/admin/settings/publish", f, true), 400)
	}
	f.Set("home_posts_per_page", "5")
	c.expect(c.request("POST", "/admin/settings", f, true), 303)
	if c.request("GET", "/", nil, false).Body.String() != home {
		t.Fatal("draft changed live pagination")
	}
	for _, preview := range []bool{true, false} {
		if !preview {
			c.expect(c.request("POST", "/admin/settings/publish", f, true), 303)
		}
		for i, path := range []string{"/", "/page/2", "/page/3"} {
			if preview {
				path = "/admin/theme-preview?path=" + url.QueryEscape(path)
			}
			w := c.request("GET", path, nil, false)
			c.expect(w, 200)
			body := w.Body.String()
			if strings.Count(body, `class="entry listing`) != []int{5, 5, 1}[i] || strings.Contains(body, "Newer posts") != (i > 0) || strings.Contains(body, "Older posts") != (i < 2) {
				t.Fatal(path, body)
			}
			for n := 1; n <= 11; n++ {
				if strings.Contains(body, fmt.Sprintf(">Entry %d</a>", n)) != ((11-n)/5 == i) {
					t.Fatalf("wrong page for entry %d on %s", n, path)
				}
			}
		}
	}
	if feed := c.request("GET", "/feed", nil, false).Body.String(); strings.Count(feed, "<item>") != 3 {
		t.Fatal(feed)
	}
	f.Del("home_posts_per_page")
	f.Set("feed_limit", "0")
	c.expect(c.request("POST", "/admin/settings/publish", f, true), 303)
	if strings.Count(c.request("GET", "/", nil, false).Body.String(), `class="entry listing`) != 5 || strings.Count(c.request("GET", "/feed", nil, false).Body.String(), "<item>") != 11 {
		t.Fatal("RSS changed pagination")
	}
}
