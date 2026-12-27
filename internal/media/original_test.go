package media_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/media"
	"ezink/internal/store"
)

func TestOriginalAndRebuild(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "instance")
	if e := instance.Init(dir, config.Default(), "writer", "synthetic test password"); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var b bytes.Buffer
	if e = jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 640, 400)), nil); e != nil {
		t.Fatal(e)
	}
	original := append([]byte(nil), b.Bytes()...)
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	exif = append(exif, []byte("synthetic-private-location")...)
	marker := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(marker[2:], uint16(len(exif)+2))
	original = append(append(append(append([]byte{}, original[:2]...), marker...), exif...), original[2:]...)
	m, e := media.Upload(s, "oriented.jpg", bytes.NewReader(original))
	if e != nil {
		t.Fatal(e)
	}
	if !m.OriginalAvailable || m.Width != 400 || m.Height != 640 {
		t.Fatal(m)
	}
	root := filepath.Join(dir, "private", "media")
	raw, e := os.ReadFile(filepath.Join(root, m.Storage))
	if e != nil || sha256.Sum256(raw) != sha256.Sum256(original) {
		t.Fatal("original differs", e)
	}
	vs, e := s.Variants(m.ID)
	if e != nil || len(vs) != 2 {
		t.Fatal(vs, e)
	}
	for _, v := range vs {
		data, e := os.ReadFile(filepath.Join(root, v.Storage))
		if e != nil || bytes.Contains(data, []byte("synthetic-private-location")) {
			t.Fatal("metadata in derivative", e)
		}
	}
	if e = os.Remove(filepath.Join(root, vs[0].Storage)); e != nil {
		t.Fatal(e)
	}
	if _, e = media.Ensure(s, m); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(root, vs[0].Storage)); e != nil {
		t.Fatal("not rebuilt", e)
	}
}
