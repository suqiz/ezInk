package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"ezink/internal/backup"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/media"
	"ezink/internal/publish"
	"ezink/internal/store"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Rewrite a valid archive and its manifest together, as an older backup creator could.
func rewriteSource(t *testing.T, src, dest, name string, missing bool) {
	t.Helper()
	f, e := os.Open(src)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	gz, e := gzip.NewReader(f)
	if e != nil {
		t.Fatal(e)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	var manifest backup.Manifest
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(tr)
		if e != nil {
			t.Fatal(e)
		}
		if h.Name == "manifest.json" {
			if e = json.Unmarshal(b, &manifest); e != nil {
				t.Fatal(e)
			}
		} else {
			files[h.Name] = b
		}
	}
	if _, ok := files[name]; !ok {
		t.Fatal("source absent from baseline")
	}
	if missing {
		delete(files, name)
		delete(manifest.Files, name)
	} else {
		files[name] = []byte("bad")
		h := sha256.Sum256(files[name])
		manifest.Files[name] = backup.File{Size: 3, SHA256: hex.EncodeToString(h[:])}
	}
	files["manifest.json"], e = json.Marshal(manifest)
	if e != nil {
		t.Fatal(e)
	}
	out, e := os.Create(dest)
	if e != nil {
		t.Fatal(e)
	}
	z := gzip.NewWriter(out)
	tw := tar.NewWriter(z)
	for n, b := range files {
		if e = tw.WriteHeader(&tar.Header{Name: n, Mode: 0600, Size: int64(len(b)), Typeflag: tar.TypeReg}); e != nil {
			t.Fatal(e)
		}
		if _, e = tw.Write(b); e != nil {
			t.Fatal(e)
		}
	}
	if e = tw.Close(); e != nil {
		t.Fatal(e)
	}
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	if e = out.Close(); e != nil {
		t.Fatal(e)
	}
}

func TestPrivateSourceIntegrity(t *testing.T) {
	for _, historical := range []bool{false, true} {
		t.Run(fmt.Sprint("historical=", historical), func(t *testing.T) {
			testPrivateSourceIntegrity(t, historical)
		})
	}
}

func testPrivateSourceIntegrity(t *testing.T, historical bool) {
	root := t.TempDir()
	dir := filepath.Join(root, "instance")
	cfg := config.Default()
	if e := instance.Init(dir, cfg, "writer", "synthetic password"); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p := publish.Publisher{Store: s, Dir: dir, BaseURL: cfg.BaseURL}
	var b bytes.Buffer
	if e = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 5))); e != nil {
		t.Fatal(e)
	}
	m, e := media.Upload(s, "unused.png", &b)
	if e != nil {
		t.Fatal(e)
	}
	// A historical re-encoded source is subject to the same digest requirement.
	if historical {
		if _, e = s.DB.Exec("UPDATE media SET original_available=0 WHERE id=?", m.ID); e != nil {
			t.Fatal(e)
		}
	}
	const body = "Synthetic Markdown · 原文\n\n**exact bytes**"
	if _, _, e = s.Save(0, store.Input{Kind: "post", Title: "Export sample", Slug: "export-sample", Body: body, Date: "2026-01-01T00:00:00Z"}, 0); e != nil {
		t.Fatal(e)
	}
	good := filepath.Join(root, "good.tgz")
	if e = backup.Create(s, &p, good, "test"); e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(dir, "private", "media", m.Storage)
	original, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	restored := filepath.Join(root, "good-restore")
	if e = backup.Restore(good, restored); e != nil {
		t.Fatal(e)
	}
	export := filepath.Join(root, "export")
	rs, e := store.Open(restored)
	if e != nil {
		t.Fatal(e)
	}
	if e = backup.ExportMarkdown(rs, export); e != nil {
		rs.Close()
		t.Fatal(e)
	}
	rs.Close()
	got, e := os.ReadFile(filepath.Join(export, "media", m.Storage))
	if e != nil || !bytes.Equal(got, original) {
		t.Fatal("exported source differs", e)
	}
	markdown, e := os.ReadFile(filepath.Join(export, "posts", "1.md"))
	if e != nil || !bytes.HasSuffix(markdown, []byte(body+"\n")) {
		t.Fatal("exported Markdown differs", e)
	}
	for _, missing := range []bool{true, false} {
		t.Run(fmt.Sprint("missing=", missing), func(t *testing.T) {
			if missing {
				e = os.Remove(source)
			} else {
				e = os.WriteFile(source, []byte("bad"), 0600)
			}
			if e != nil {
				t.Fatal(e)
			}
			defer os.WriteFile(source, original, 0600)
			out := filepath.Join(root, fmt.Sprint("bad-", missing, ".tgz"))
			err := backup.Create(s, &p, out, "test")
			if err == nil || !strings.Contains(err.Error(), m.ID) {
				t.Errorf("create must identify media %s, got %v", m.ID, err)
			}
			if _, err = os.Stat(out); !os.IsNotExist(err) {
				t.Error("failed backup left output")
			}
			archive := filepath.Join(root, fmt.Sprint("crafted-", missing, ".tgz"))
			rewriteSource(t, good, archive, "private/media/"+m.Storage, missing)
			into := filepath.Join(root, fmt.Sprint("restore-", missing))
			err = backup.Restore(archive, into)
			if err == nil || !strings.Contains(err.Error(), m.ID) {
				t.Errorf("restore must identify media %s, got %v", m.ID, err)
			}
			if _, err = os.Stat(into); !os.IsNotExist(err) {
				t.Error("failed restore left directory")
			}
		})
	}
}
