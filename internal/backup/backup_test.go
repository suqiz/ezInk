package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ezink/internal/backup"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/media"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func TestBackupRestoreAndExport(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "source")
	if e := instance.Init(dir, config.Default(), "writer", "synthetic password only"); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p := publish.Publisher{Store: s, Dir: dir, BaseURL: config.Default().BaseURL}
	themeDir := filepath.Join(dir, "themes", "minimal")
	if e = os.MkdirAll(themeDir, 0700); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"theme.toml", "layout.html", "style.css"} {
		b, e := os.ReadFile(filepath.Join("../../examples/theme/minimal", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(themeDir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	site, e := s.Site(false)
	if e != nil {
		t.Fatal(e)
	}
	site.Theme = "minimal"
	site.Navigation = []store.Nav{{Label: "Home", URL: "/"}}
	if e = s.SaveSite(site); e != nil {
		t.Fatal(e)
	}
	if _, e = p.Build(publish.Change{Site: true}); e != nil {
		t.Fatal(e)
	}
	var data bytes.Buffer
	if e = png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 3, 3))); e != nil {
		t.Fatal(e)
	}
	m, e := media.Upload(s, "sample.png", &data)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.SaveCategory(0, "notes", "Notes"); e != nil {
		t.Fatal(e)
	}
	cats, e := s.Categories()
	if e != nil {
		t.Fatal(e)
	}
	id, rev, e := s.Save(0, store.Input{Kind: "post", Title: "Sample", Slug: "sample", Body: "Published ![sample](media:" + m.ID + ")", Date: "2026-01-01T00:00:00Z", Categories: []int64{cats[0].ID}}, 0)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Build(publish.Change{ContentID: id, Revision: rev}); e != nil {
		t.Fatal(e)
	}
	_, draft, e := s.Save(id, store.Input{Kind: "post", Title: "Sample", Slug: "sample", Body: "Private draft", Date: "2026-01-01T00:00:00Z", Baseline: rev}, 0)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.SessionPut("hash", "csrf", "2099-01-01T00:00:00Z"); e != nil {
		t.Fatal(e)
	}
	archive := filepath.Join(root, "backup.tar.gz")
	if e = backup.Create(s, &p, archive, "test"); e != nil {
		t.Fatal(e)
	}
	if e = backup.Create(s, &p, archive, "test"); e == nil {
		t.Fatal("overwrote backup")
	}
	export := filepath.Join(root, "markdown")
	if e = backup.ExportMarkdown(s, export); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(filepath.Join(export, "posts", "1.md"))
	if e != nil || !strings.Contains(string(b), "Private draft") {
		t.Fatal(e)
	}
	if e = backup.ExportMarkdown(s, export); e == nil {
		t.Fatal("overwrote export")
	}
	into := filepath.Join(root, "restored")
	if e = backup.Restore(archive, into); e != nil {
		t.Fatal(e)
	}
	if e = backup.Restore(archive, into); e == nil {
		t.Fatal("overwrote restored instance")
	}
	raw, e := os.ReadFile(archive)
	if e != nil {
		t.Fatal(e)
	}
	raw[len(raw)-1] ^= 0xff
	corrupt := filepath.Join(root, "corrupt.tgz")
	if e = os.WriteFile(corrupt, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = backup.Restore(corrupt, filepath.Join(root, "corrupt-restored")); e == nil {
		t.Fatal("accepted corrupt gzip")
	}

	restored, e := store.Open(into)
	if e != nil {
		t.Fatal(e)
	}
	defer restored.Close()
	c, e := restored.Content(id)
	if e != nil || c.Current != draft || c.Published != rev || c.PublicID != 1 {
		t.Fatal(c, e)
	}
	if _, e = restored.SessionGet("hash"); e == nil {
		t.Fatal("restored session survived")
	}
	restoredSite, e := restored.Site(true)
	if e != nil || restoredSite.Theme != "minimal" || len(restoredSite.Navigation) != 1 {
		t.Fatal(restoredSite, e)
	}
	rm, e := restored.Media(m.ID)
	if e != nil || rm.Digest != m.Digest {
		t.Fatal(rm, e)
	}
	old, _, e := p.Current()
	if e != nil {
		t.Fatal(e)
	}
	rp := publish.Publisher{Store: restored, Dir: into, BaseURL: config.Default().BaseURL}
	current, _, e := rp.Current()
	if e != nil {
		t.Fatal(e)
	}
	for file, h := range old.Files {
		if current.Files[file] != h {
			t.Fatalf("different output %s", file)
		}
	}
}
func TestRestoreAfterUnusedCategoryDeletion(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "source")
	cfg := config.Default()
	if err := instance.Init(dir, cfg, "writer", "synthetic password only"); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p := publish.Publisher{Store: s, Dir: dir, BaseURL: cfg.BaseURL}
	if err := s.SaveCategory(0, "unused", "Old name"); err != nil {
		t.Fatal(err)
	}
	original, err := p.Build(publish.Change{Site: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteCategory(1); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(root, "after-delete.tgz")
	if err := backup.Create(s, &p, archive, "test"); err != nil {
		t.Fatal(err)
	}
	if err := backup.Restore(archive, filepath.Join(root, "restored")); err != nil {
		t.Error(err)
	}
	if err := s.SaveCategory(0, "new", "New name"); err != nil {
		t.Fatal(err)
	}
	if err := p.Rollback(original.ID); err != nil {
		t.Fatal(err)
	}
	cats, err := s.Categories()
	if err != nil || len(cats) != 1 || cats[0].PublishedName != "" {
		t.Fatalf("rollback applied a deleted category name to its replacement: %+v %v", cats, err)
	}
}

func TestRejectMaliciousArchives(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name string
		kind byte
	}{{"../escape", tar.TypeReg}, {"/absolute", tar.TypeReg}, {"private/media/link", tar.TypeSymlink}, {"themes/../../escape", tar.TypeReg}} {
		file := filepath.Join(root, "bad.tgz")
		f, e := os.Create(file)
		if e != nil {
			t.Fatal(e)
		}
		gz := gzip.NewWriter(f)
		tw := tar.NewWriter(gz)
		if e = tw.WriteHeader(&tar.Header{Name: tc.name, Typeflag: tc.kind, Linkname: "../escape", Mode: 0600}); e != nil {
			t.Fatal(e)
		}
		tw.Close()
		gz.Close()
		f.Close()
		into := filepath.Join(root, "new")
		if e = backup.Restore(file, into); e == nil {
			t.Fatalf("accepted %s", tc.name)
		}
		if _, e = os.Stat(into); !os.IsNotExist(e) {
			t.Fatal("failed restore left directory")
		}
	}
	if _, e := os.Stat(filepath.Join(root, "escape")); !os.IsNotExist(e) {
		t.Fatal("path traversal")
	}
}
