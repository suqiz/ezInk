package importwp

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/publish"
	"ezink/internal/render"
	"ezink/internal/store"
)

func TestImportRepetitionAndConflict(t *testing.T) {
	root := t.TempDir()
	uploads := filepath.Join(root, "uploads")
	if e := os.MkdirAll(filepath.Join(uploads, "2026"), 0700); e != nil {
		t.Fatal(e)
	}
	var imageData bytes.Buffer
	if e := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 3, 3))); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(uploads, "2026", "sample.png"), imageData.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	input, e := os.ReadFile("../../testdata/wordpress.xml")
	if e != nil {
		t.Fatal(e)
	}
	dir := filepath.Join(root, "instance")
	if e = instance.Init(dir, config.Default(), "test", "synthetic password only"); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	opt := Options{Uploads: uploads, Timezone: "UTC", Store: s}
	report, e := Run(bytes.NewReader(input), opt)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range report.Entries {
		if entry.Status != "ready" {
			t.Fatalf("dry run: %+v", entry)
		}
	}
	cs, e := s.Contents()
	if e != nil || len(cs) != 0 {
		t.Fatal("dry run modified database")
	}
	opt.Apply = true
	report, e = Run(bytes.NewReader(input), opt)
	if e != nil {
		t.Fatal(e)
	}
	for _, entry := range report.Entries {
		if entry.Status != "imported" {
			t.Fatalf("apply: %+v", entry)
		}
	}
	cs, e = s.Contents()
	if e != nil || len(cs) != 2 {
		t.Fatal(cs, e)
	}
	var post, page store.Content
	for _, c := range cs {
		if c.Kind == "post" {
			post = c
		} else {
			page = c
		}
	}
	rev, e := s.Revision(post.Current)
	if e != nil {
		t.Fatal(e)
	}
	html, e := render.Markdown(rev.Body, func(string) (string, error) { return "/media/sample.png", nil })
	if e != nil {
		t.Fatal(e)
	}
	for _, want := range []string{"<sub>2</sub>", "<sup>2</sup>", "<strong>bold</strong>", "/about", "https://doi.org/10.0000/example", "/media/sample.png"} {
		if !strings.Contains(html, want) {
			t.Fatalf("missing %s in %s", want, html)
		}
	}
	p := publish.Publisher{Store: s, Dir: dir, BaseURL: config.Default().BaseURL}
	if _, e = p.Build(publish.Change{ContentID: page.ID, Revision: page.Current}); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Build(publish.Change{ContentID: post.ID, Revision: post.Current}); e != nil {
		t.Fatal(e)
	}
	report, e = Run(bytes.NewReader(input), opt)
	if e != nil {
		t.Fatal(e)
	}
	for _, x := range report.Entries {
		if x.Kind != "attachment" && x.Status != "unchanged" {
			t.Fatalf("repeat: %+v", x)
		}
	}
	in := store.Input{Kind: "post", Title: rev.Title, Slug: rev.Slug, Body: "Local edit", Language: rev.Language, Date: rev.Date, Baseline: rev.ID}
	if _, _, e = s.Save(post.ID, in, 0); e != nil {
		t.Fatal(e)
	}
	report, e = Run(bytes.NewReader(input), opt)
	if e != nil {
		t.Fatal(e)
	}
	found := false
	for _, x := range report.Entries {
		if x.Kind == "post" && x.Status == "conflict" {
			found = true
		}
	}
	if !found {
		t.Fatal("local conflict missed")
	}
}
func TestInvalidInputAndMissingAttachments(t *testing.T) {
	b, e := os.ReadFile("../../testdata/wordpress.xml")
	if e != nil {
		t.Fatal(e)
	}
	s := strings.Replace(string(b), "2026/sample.png</wp:meta_value>", "../secret.png</wp:meta_value>", 1)
	s = strings.Replace(s, "2026-01-01 12:00:00", "not a date", 1)
	s = strings.Replace(s, "wp:paragraph", "wp:unknown", 1)
	s = strings.Replace(s, "<wp:status>publish</wp:status>", "<wp:status>trash</wp:status>", 1)
	r, e := Run(strings.NewReader(s), Options{Uploads: t.TempDir(), Timezone: "UTC"})
	if e != nil {
		t.Fatal(e)
	}
	blocked, skipped := 0, 0
	for _, x := range r.Entries {
		if x.Status == "blocked" {
			blocked++
		}
		if x.Status == "skipped" {
			skipped++
		}
	}
	if blocked != 2 || skipped != 1 {
		t.Fatalf("%+v", r)
	}
	if _, e = Run(strings.NewReader("<bad>"), Options{Timezone: "UTC"}); e == nil {
		t.Fatal("invalid XML accepted")
	}
	if _, e = readUpload(t.TempDir(), "../secret"); e == nil {
		t.Fatal("traversal accepted")
	}
}

func TestEmphasisWhitespaceAndUnknownBlocks(t *testing.T) {
	c := converter{image: func(string) (string, bool) { return "", false }}
	md, e := c.convert("<!-- wp:custom/widget --><p>Before <strong> bold </strong> after.</p><!-- /wp:custom/widget -->")
	if e != nil || len(c.warnings) == 0 {
		t.Fatal(md, e, c.warnings)
	}
	rendered, e := render.Markdown(md, func(string) (string, error) { return "", nil })
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(rendered, "<strong>bold</strong>") || strings.Contains(rendered, "**") {
		t.Fatal(rendered)
	}
}
