package media_test

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/media"
	"ezink/internal/store"
)

func TestCheckedUploadAndPrivateMetadata(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if e := instance.Init(dir, config.Default(), "writer", auth.Token()); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var data bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	if e = png.Encode(&data, img); e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	results := make(chan string, 2)
	for _, name := range []string{"first.png", "renamed.png"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			m, dup, e := media.UploadChecked(s, name, bytes.NewReader(data.Bytes()), false)
			if e != nil {
				results <- "error"
				return
			}
			if dup != nil {
				results <- "duplicate:" + dup.ID
			} else {
				results <- "created:" + m.ID
			}
		}(name)
	}
	wg.Wait()
	close(results)
	var created, duplicate string
	for r := range results {
		if len(r) > 8 && r[:8] == "created:" {
			created = r[8:]
		} else if len(r) > 10 && r[:10] == "duplicate:" {
			duplicate = r[10:]
		} else {
			t.Fatal(r)
		}
	}
	if created == "" || created != duplicate {
		t.Fatalf("created=%s duplicate=%s", created, duplicate)
	}
	original, e := s.Media(created)
	if e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(dir, "private", "media", original.Storage)
	damaged := bytes.Clone(data.Bytes())
	damaged[0] ^= 1
	if e = os.WriteFile(source, damaged, 0600); e != nil {
		t.Fatal(e)
	}
	if _, match, err := media.UploadChecked(s, "again.png", bytes.NewReader(data.Bytes()), false); match != nil || err == nil {
		t.Fatal("corrupt original offered for reuse")
	}
	if e = os.WriteFile(source, data.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("UPDATE media SET original_available=0 WHERE id=?", created); e != nil {
		t.Fatal(e)
	}
	copy, dup, e := media.UploadChecked(s, "copy.png", bytes.NewReader(data.Bytes()), false)
	if e != nil || dup != nil || copy.ID == created {
		t.Fatal(copy, dup, e)
	}
	if e = s.SaveMediaMetadata(created, "  东京会议  ", "  私有说明  "); e != nil {
		t.Fatal(e)
	}
	if e = s.SaveMediaMetadata(created, string(bytes.Repeat([]byte("中"), 121)), ""); e == nil {
		t.Fatal("accepted long name")
	}
	if e = s.SaveMediaMetadata(created, "", string(bytes.Repeat([]byte("中"), 1001))); e == nil {
		t.Fatal("accepted long description")
	}
	result, e := s.QueryMedia(store.MediaFilter{Search: "私有说明", Limit: 20})
	if e != nil || result.All != 1 || result.Images[0].DisplayName != "东京会议" {
		t.Fatal(result, e)
	}
	if e = s.SaveMediaMetadata(created, "", ""); e != nil {
		t.Fatal(e)
	}
	result, e = s.QueryMedia(store.MediaFilter{Search: "私有说明", Limit: 20})
	if e != nil || result.All != 0 {
		t.Fatal(result, e)
	}
}

func TestSizeBackfillResumesAndChecksDigest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if e := instance.Init(dir, config.Default(), "writer", auth.Token()); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var b bytes.Buffer
	if e = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))); e != nil {
		t.Fatal(e)
	}
	m, e := media.Upload(s, "source.png", bytes.NewReader(b.Bytes()))
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("DELETE FROM media_library WHERE media_id=?", m.ID); e != nil {
		t.Fatal(e)
	}
	source := filepath.Join(dir, "private", "media", m.Storage)
	if e = os.WriteFile(source, []byte("corrupt"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = media.BackfillSizes(s); e == nil {
		t.Fatal("accepted corrupt source")
	}
	if e = os.WriteFile(source, b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if e = media.BackfillSizes(s); e != nil {
		t.Fatal(e)
	}
	if e = media.BackfillSizes(s); e != nil {
		t.Fatal(e)
	}
	r, e := s.QueryMedia(store.MediaFilter{IDs: []string{m.ID}, Limit: 1})
	if e != nil || r.Images[0].Size != int64(b.Len()) {
		t.Fatal(r, e)
	}
}
