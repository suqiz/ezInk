package publish

import (
	"fmt"
	"html/template"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ezink/internal/buildinfo"
	"ezink/internal/render"
	"ezink/internal/store"
)

func TestIncrementalMatchesIndependentFullBuild(t *testing.T) {
	p := fixture(t)
	compare := func(change Change) {
		t.Helper()
		incremental, err := p.Build(change)
		if err != nil {
			t.Fatal(err)
		}
		full, err := p.Build(Change{Full: true})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(incremental.Routes, full.Routes) || !reflect.DeepEqual(incremental.Files, full.Files) {
			t.Fatalf("incremental output differs from full build\nroutes: %v\nfiles: %v", reflect.DeepEqual(incremental.Routes, full.Routes), reflect.DeepEqual(incremental.Files, full.Files))
		}
		for file := range full.Files {
			a, e := os.ReadFile(filepath.Join(p.Dir, "releases", incremental.ID, "public", file))
			if e != nil {
				t.Fatal(e)
			}
			b, e := os.ReadFile(filepath.Join(p.Dir, "releases", full.ID, "public", file))
			if e != nil {
				t.Fatal(e)
			}
			if string(a) != string(b) {
				t.Fatalf("different file %s", file)
			}
		}
	}
	date := "2026-01-01T00:00:00Z"
	id, rev, err := p.Store.Save(0, store.Input{Kind: "post", Title: "Original", Slug: "original", Body: "Text\n\n## Heading", Date: date}, 0)
	if err != nil {
		t.Fatal(err)
	}
	compare(Change{ContentID: id, Revision: rev})
	id2, rev2, err := p.Store.Save(0, store.Input{Kind: "post", Title: "Second", Slug: "second", Body: "Other text", Date: date}, 0)
	if err != nil {
		t.Fatal(err)
	}
	compare(Change{ContentID: id2, Revision: rev2})
	_, rev, err = p.Store.Save(id, store.Input{Kind: "post", Title: "Changed", Slug: "original", Body: "Changed text", Date: date, Baseline: rev}, 0)
	if err != nil {
		t.Fatal(err)
	}
	compare(Change{ContentID: id, Revision: rev})
	if err = p.Store.SaveCategory(0, "notes", "Notes"); err != nil {
		t.Fatal(err)
	}
	cats, err := p.Store.Categories()
	if err != nil {
		t.Fatal(err)
	}
	_, rev, err = p.Store.Save(id, store.Input{Kind: "post", Title: "Changed", Slug: "original", Body: "Changed text", Date: date, Baseline: rev, Categories: []int64{cats[0].ID}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	compare(Change{ContentID: id, Revision: rev, Site: true})
	compare(Change{ContentID: id2, Withdraw: true})
	site, err := p.Store.Site(false)
	if err != nil {
		t.Fatal(err)
	}
	site.Title = "Changed site"
	if err = p.Store.SaveSite(site); err != nil {
		t.Fatal(err)
	}
	compare(Change{Site: true})
	// A custom theme may access the full content of list items.
	dir := filepath.Join(p.Dir, "themes", "minimal")
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"theme.toml", "layout.html", "style.css"} {
		b, e := os.ReadFile(filepath.Join("..", "..", "examples", "theme", "minimal", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	site.Theme = "minimal"
	if err = p.Store.SaveSite(site); err != nil {
		t.Fatal(err)
	}
	compare(Change{Site: true})
}

func TestMarkdownCacheExcludesMediaAndBypassesOnError(t *testing.T) {
	var c markdownCache
	resolver := func(string) (render.Image, error) { return render.Image{URL: "/media/a", Width: 10, Height: 10}, nil }
	for i := 0; i < 2; i++ {
		if _, e := c.render("hello **world**", resolver); e != nil {
			t.Fatal(e)
		}
	}
	if c.hits != 1 || c.misses != 1 {
		t.Fatalf("hits=%d misses=%d", c.hits, c.misses)
	}
	for i := 0; i < 2; i++ {
		if _, e := c.render("![alt](media:abc)", resolver); e != nil {
			t.Fatal(e)
		}
	}
	if c.hits != 1 || c.misses != 3 {
		t.Fatalf("media was cached: hits=%d misses=%d", c.hits, c.misses)
	}
}

func TestPageReuseAndThemeStylesheetInvalidation(t *testing.T) {
	dir := t.TempDir()
	theme := &render.Theme{Prefix: "/assets/shared/", CSS: "/assets/shared/a.css", Templates: template.Must(template.New("test").Parse(`{{define "list"}}{{.CSS}}{{end}}`))}
	first := &Manifest{PageInputs: map[string]string{}}
	view := render.View{Title: "Title"}
	data, err := (pageRenderer{manifest: first, theme: theme}).execute("list", "index.html", view)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "index.html"), data, 0600); err != nil {
		t.Fatal(err)
	}
	previous := &Manifest{RenderVersion: buildinfo.Render, PageInputs: first.PageInputs, Files: map[string]string{"index.html": sum(data)}}
	// Removing the template proves a hit does not execute it.
	theme.Templates = template.New("empty")
	next := &Manifest{PageInputs: map[string]string{}}
	got, err := (pageRenderer{manifest: next, previous: previous, previousRoot: dir, theme: theme}).execute("list", "index.html", view)
	if err != nil || string(got) != string(data) {
		t.Fatalf("reuse failed: %s, %v", got, err)
	}
	// A damaged cached page must be rendered again instead of reused.
	if err = os.WriteFile(filepath.Join(dir, "index.html"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	theme.Templates = template.Must(template.New("test").Parse(`{{define "list"}}{{.CSS}}{{end}}`))
	got, err = (pageRenderer{manifest: next, previous: previous, previousRoot: dir, theme: theme}).execute("list", "index.html", view)
	if err != nil || string(got) != string(data) {
		t.Fatalf("corrupt cached output accepted: %s, %v", got, err)
	}
	theme.CSS = "/assets/shared/b.css"
	theme.Templates = template.Must(template.New("test").Parse(`{{define "list"}}{{.CSS}}{{end}}`))
	got, err = (pageRenderer{manifest: next, previous: previous, previousRoot: dir, theme: theme}).execute("list", "index.html", view)
	if err != nil || string(got) != theme.CSS {
		t.Fatalf("stylesheet change not rendered: %s, %v", got, err)
	}
}

func TestPublishBatchMatchesIndividualRevisions(t *testing.T) {
	p := fixture(t)
	if err := p.Store.SaveCategory(0, "alpha", "Alpha"); err != nil {
		t.Fatal(err)
	}
	cats, err := p.Store.Categories()
	if err != nil {
		t.Fatal(err)
	}
	pointers := map[int64]int64{}
	for i := 0; i < 405; i++ {
		id, rev, e := p.Store.Save(0, store.Input{Kind: "post", Title: fmt.Sprintf("Post %d", i), Slug: fmt.Sprintf("post-%d", i), Body: "body", Date: "2026-01-01T00:00:00Z", Categories: []int64{cats[0].ID}}, 0)
		if e != nil {
			t.Fatal(e)
		}
		pointers[id] = rev
	}
	result, err := p.Store.RevisionsForPublish(pointers)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != len(pointers) {
		t.Fatalf("got %d revisions", len(result))
	}
	for _, r := range result {
		single, e := p.Store.Revision(r.ID)
		if e != nil {
			t.Fatal(e)
		}
		if !reflect.DeepEqual(r, single) {
			t.Fatalf("batch and single mismatch for %d", r.ID)
		}
	}
	for id := range pointers {
		pointers[id] = 999999999
		break
	}
	if _, err = p.Store.RevisionsForPublish(pointers); err == nil {
		t.Fatal("accepted a missing revision")
	}
}

func TestThemePreviewCacheIsolation(t *testing.T) {
	p := fixture(t)
	in := store.Input{Kind: "post", Title: "Public title", Slug: "public-title", Body: "Published words", Date: "2026-01-01T00:00:00Z"}
	id, rev, err := p.Store.Save(0, in, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Build(Change{ContentID: id, Revision: rev}); err != nil {
		t.Fatal(err)
	}
	in.Body = "Private draft words"
	in.Baseline = rev
	if _, _, err = p.Store.Save(id, in, 0); err != nil {
		t.Fatal(err)
	}
	publicHits, publicMisses := p.markdown.hits, p.markdown.misses
	resolver := func(string) (render.Image, error) { t.Fatal("unexpected media resolver"); return render.Image{}, nil }
	for i := 0; i < 2; i++ {
		b, e := p.Preview("/", resolver)
		if e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(string(b), "Published words") || strings.Contains(string(b), "Private draft words") {
			t.Fatal("preview leaked draft or omitted published content")
		}
	}
	if p.previewMarkdown.hits != 1 || p.previewMarkdown.misses != 1 {
		t.Fatalf("preview cache hits=%d misses=%d", p.previewMarkdown.hits, p.previewMarkdown.misses)
	}
	if p.markdown.hits != publicHits || p.markdown.misses != publicMisses {
		t.Fatal("preview touched public cache")
	}
}

func BenchmarkArchivePageInputs(b *testing.B) {
	theme := &render.Theme{Templates: template.Must(template.New("test").Parse(`{{define "archive"}}{{.Total}}{{end}}`))}
	r := pageRenderer{manifest: &Manifest{PageInputs: map[string]string{}}, theme: theme}
	v := render.View{Total: 1000}
	for i := range v.Total {
		v.Posts = append(v.Posts, render.Post{Title: fmt.Sprint(i), Year: "2026", HTML: template.HTML(strings.Repeat("<p>Example text</p>", 100))})
	}
	v.Years = render.GroupYears(v.Posts)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.execute("archive", "archives.html", v); err != nil {
			b.Fatal(err)
		}
	}
}

func TestArchiveFingerprintIncludesBothPostViews(t *testing.T) {
	r := pageRenderer{theme: &render.Theme{}}
	post := render.Post{Title: "Same", HTML: "<p>Original</p>"}
	changed := post
	changed.HTML = "<p>Changed</p>"
	year := render.Year{Label: "2026", Posts: []render.Post{post}}
	views := []render.View{
		{Posts: []render.Post{post}, Years: []render.Year{year}},
		{Posts: []render.Post{changed}, Years: []render.Year{year}},
		{Posts: []render.Post{post}, Years: []render.Year{{Label: "2026", Posts: []render.Post{changed}}}},
		{Posts: []render.Post{post}, Years: []render.Year{{Label: "2025", Posts: []render.Post{post}}}},
		{Posts: []render.Post{post, changed}},
		{Posts: []render.Post{changed, post}},
		{}, {Posts: []render.Post{}}, {Years: []render.Year{}},
	}
	seen := map[string]int{}
	for i, v := range views {
		key, err := r.fingerprint("archive", v)
		if err != nil {
			t.Fatal(err)
		}
		if j, ok := seen[key]; ok {
			t.Fatalf("archive views %d and %d share a fingerprint", j, i)
		}
		seen[key] = i
	}
}
