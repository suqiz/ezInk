package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"ezink/internal/auth"
	"ezink/internal/store"
)

const MaxBytes = 12 << 20
const MaxPixels = 16_000_000

// Limit decoded images to one at a time, including imports and backfill.
var processing sync.Mutex

func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func decode(name string, r io.Reader) ([]byte, image.Image, string, string, error) {
	if name != filepath.Base(name) || strings.ContainsAny(name, "\\/") {
		return nil, nil, "", "", fmt.Errorf("invalid filename")
	}
	b, e := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if e != nil {
		return nil, nil, "", "", e
	}
	if len(b) > MaxBytes {
		return nil, nil, "", "", fmt.Errorf("image exceeds size limit")
	}
	cfg, format, e := image.DecodeConfig(bytes.NewReader(b))
	if e != nil {
		return nil, nil, "", "", fmt.Errorf("invalid image")
	}
	ext := strings.ToLower(filepath.Ext(name))
	mime, suffix := "", ""
	switch format {
	case "jpeg":
		if ext != ".jpg" && ext != ".jpeg" {
			return nil, nil, "", "", fmt.Errorf("image extension mismatch")
		}
		mime, suffix = "image/jpeg", ".jpg"
	case "png":
		if ext != ".png" {
			return nil, nil, "", "", fmt.Errorf("image extension mismatch")
		}
		mime, suffix = "image/png", ".png"
	default:
		return nil, nil, "", "", fmt.Errorf("only JPEG and PNG are supported")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, nil, "", "", fmt.Errorf("image exceeds pixel limit")
	}
	img, _, e := image.Decode(bytes.NewReader(b))
	if e != nil {
		return nil, nil, "", "", fmt.Errorf("invalid image data")
	}
	if format == "jpeg" {
		img = orient(img, jpegOrientation(b))
	}
	return b, img, mime, suffix, nil
}
func Validate(name string, r io.Reader) error {
	processing.Lock()
	defer processing.Unlock()
	_, _, _, _, e := decode(name, r)
	return e
}
func Upload(s *store.Store, name string, r io.Reader) (store.Media, error) {
	m, _, e := UploadChecked(s, name, r, true)
	return m, e
}

// UploadChecked serializes validation, duplicate lookup and creation. The
// caller makes any duplicate decision after this function releases the lock.
func UploadChecked(s *store.Store, name string, r io.Reader, copy bool) (store.Media, *store.Media, error) {
	processing.Lock()
	defer processing.Unlock()
	var m store.Media
	b, img, mime, suffix, e := decode(name, r)
	if e != nil {
		return m, nil, e
	}
	digest := hash(b)
	if !copy {
		candidates, e := s.DuplicateMedia(digest)
		if e != nil {
			return m, nil, e
		}
		for _, candidate := range candidates {
			path := filepath.Join(s.Dir, "private", "media", candidate.Storage)
			st, err := os.Lstat(path)
			if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(b)) {
				continue
			}
			existing, err := os.ReadFile(path)
			if err == nil && bytes.Equal(existing, b) {
				return m, &candidate, nil
			}
		}
		if len(candidates) > 0 {
			return m, nil, fmt.Errorf("Matching originals are missing or damaged. Restore them from backup before retrying.")
		}
	}
	id := auth.Digest(auth.Token())[:32]
	m = store.Media{ID: id, Original: name, Storage: id + "-" + digest + suffix, MIME: mime, Digest: digest, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), OriginalAvailable: true}
	dir := filepath.Join(s.Dir, "private", "media")
	if e = os.MkdirAll(dir, 0700); e != nil {
		return store.Media{}, nil, e
	}
	if e = writeNew(filepath.Join(dir, m.Storage), b); e != nil {
		return store.Media{}, nil, e
	}
	vs, e := makeVariants(dir, m, img)
	if e == nil {
		e = s.AddMediaWithVariants(m, int64(len(b)), vs)
	}
	if e != nil {
		os.Remove(filepath.Join(dir, m.Storage))
		removeVariants(dir, vs)
		return store.Media{}, nil, e
	}
	return m, nil, nil
}
func writeNew(path string, b []byte) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e == nil {
		e = ce
	}
	if e != nil {
		os.Remove(path)
	}
	return e
}
func removeVariants(dir string, vs []store.Variant) {
	for _, v := range vs {
		os.Remove(filepath.Join(dir, v.Storage))
	}
}
func RemoveFiles(dir string, m store.Media, vs []store.Variant) error {
	removeVariants(dir, vs)
	os.Remove(filepath.Join(dir, ThumbnailName(m.Storage)))
	e := os.Remove(filepath.Join(dir, m.Storage))
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

// VerifySources checks every stored source, including unused media and historical
// re-encodings. Existing derivatives do not prove that the source is recoverable.
func VerifySources(s *store.Store) error {
	all, err := s.MediaList()
	if err != nil {
		return err
	}
	for _, m := range all {
		name := filepath.Join(s.Dir, "private", "media", m.Storage)
		info, err := os.Lstat(name)
		if err != nil {
			return fmt.Errorf("media %s source: %w", m.ID, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("media %s source is not a regular file", m.ID)
		}
		f, err := os.Open(name)
		if err != nil {
			return fmt.Errorf("media %s source: %w", m.ID, err)
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		closeErr := f.Close()
		if err != nil {
			return fmt.Errorf("media %s source: %w", m.ID, err)
		}
		if closeErr != nil {
			return fmt.Errorf("media %s source: %w", m.ID, closeErr)
		}
		if hex.EncodeToString(h.Sum(nil)) != m.Digest {
			return fmt.Errorf("media %s source digest mismatch", m.ID)
		}
	}
	return nil
}

// Ensure verifies stored variants and recreates them from the best available source.
func Ensure(s *store.Store, m store.Media) ([]store.Variant, error) {
	processing.Lock()
	defer processing.Unlock()
	dir := filepath.Join(s.Dir, "private", "media")
	vs, e := s.Variants(m.ID)
	if e != nil {
		return nil, e
	}
	if len(vs) > 0 {
		valid := true
		for _, v := range vs {
			b, err := os.ReadFile(filepath.Join(dir, v.Storage))
			if err != nil || hash(b) != v.Digest {
				valid = false
				break
			}
		}
		if valid {
			return vs, nil
		}
	}
	b, e := os.ReadFile(filepath.Join(dir, m.Storage))
	if e != nil {
		return nil, e
	}
	if hash(b) != m.Digest {
		return nil, fmt.Errorf("media source digest mismatch")
	}
	_, img, _, _, e := decode(m.Storage, bytes.NewReader(b))
	if e != nil {
		return nil, e
	}
	fresh, e := makeVariants(dir, m, img)
	if e != nil {
		return nil, e
	}
	if e = s.SetVariants(m.ID, fresh); e != nil {
		return nil, e
	}
	return fresh, nil
}
func Backfill(s *store.Store) error {
	if e := BackfillSizes(s); e != nil {
		return e
	}
	all, e := s.MediaList()
	if e != nil {
		return e
	}
	for _, m := range all {
		if _, e = Ensure(s, m); e != nil {
			return fmt.Errorf("media %s: %w", m.ID, e)
		}
	}
	return nil
}
func PublicName(m store.Media) string {
	if m.MIME == "image/png" {
		return m.Digest + ".png"
	}
	return m.Digest + ".jpg"
}
func VariantName(v store.Variant) string {
	ext := ".jpg"
	if v.MIME == "image/png" {
		ext = ".png"
	}
	return v.Digest + ext
}
func ThumbnailName(storage string) string { return "thumb-" + storage + ".png" }
