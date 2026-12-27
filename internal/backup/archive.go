package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"ezink/internal/config"
	"ezink/internal/media"
	"ezink/internal/publish"
	"ezink/internal/store"
)

const Format = 1
const MaxArchiveBytes int64 = 2 << 30
const MaxFiles = 100000
const maxArchiveBytes = MaxArchiveBytes
const maxFiles = MaxFiles

type File struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type Manifest struct {
	Format  int             `json:"format"`
	Version string          `json:"version"`
	Current string          `json:"current_release"`
	Files   map[string]File `json:"files"`
}

func digest(r io.Reader) (File, error) {
	h := sha256.New()
	n, e := io.Copy(h, r)
	return File{n, hex.EncodeToString(h.Sum(nil))}, e
}
func allowed(p string) bool {
	if p == "" || p == "." || p == ".." || path.Clean(p) != p || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "../") || strings.ContainsAny(p, "\\\x00:") {
		return false
	}
	return p == "config.toml" || p == "private/ezink.db" || strings.HasPrefix(p, "private/media/") || strings.HasPrefix(p, "themes/") || strings.HasPrefix(p, "releases/")
}
func outside(dir, out string) error {
	a, e := filepath.Abs(dir)
	if e != nil {
		return e
	}
	b, e := filepath.Abs(out)
	if e != nil {
		return e
	}
	rel, e := filepath.Rel(a, b)
	if e != nil {
		return e
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("output must be outside the instance")
	}
	return nil
}

// Create requires the caller to hold the instance lock.
func Create(s *store.Store, p *publish.Publisher, out, version string) error {
	if e := outside(s.Dir, out); e != nil {
		return e
	}
	if e := media.VerifySources(s); e != nil {
		return fmt.Errorf("backup media: %w", e)
	}
	cur, _, e := p.Current()
	if e != nil {
		return e
	}
	if _, e = p.ReadManifest(cur.ID, true); e != nil {
		return e
	}
	temp, e := os.MkdirTemp(s.Dir, ".backup-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(temp)
	if e = os.Mkdir(filepath.Join(temp, "private"), 0700); e != nil {
		return e
	}
	snapshot := filepath.Join(temp, "private", "ezink.db")
	if _, e = s.DB.Exec("VACUUM INTO ?", snapshot); e != nil {
		return fmt.Errorf("database snapshot: %w", e)
	}
	if e = os.Chmod(snapshot, 0600); e != nil {
		return e
	}
	// Never distribute live session credentials with an instance snapshot.
	copyDB, e := store.Open(temp)
	if e != nil {
		return e
	}
	_, e = copyDB.DB.Exec("PRAGMA secure_delete=ON; DELETE FROM sessions")
	closeErr := copyDB.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	files := map[string]string{"config.toml": filepath.Join(s.Dir, "config.toml"), "private/ezink.db": snapshot}
	for _, dir := range []string{"private/media", "themes", "releases"} {
		root := filepath.Join(s.Dir, filepath.FromSlash(dir))
		if _, e = os.Lstat(root); os.IsNotExist(e) {
			continue
		} else if e != nil {
			return e
		}
		e = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(s.Dir, p)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if dir == "releases" {
				parts := strings.Split(rel, "/")
				if len(parts) > 1 && strings.HasPrefix(parts[1], ".stage-") && d.IsDir() {
					return filepath.SkipDir
				}
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("symlink rejected: %s", rel)
			}
			if d.IsDir() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() || !allowed(rel) {
				return fmt.Errorf("invalid backup file: %s", rel)
			}
			files[rel] = p
			return nil
		})
		if e != nil {
			return e
		}
	}
	if len(files) > maxFiles {
		return fmt.Errorf("backup contains %d files (limit %d). Review releases and confirm cleanup before retrying", len(files), maxFiles)
	}
	var expected int64
	for _, name := range files {
		info, err := os.Lstat(name)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid backup file")
		}
		expected += info.Size()
		if expected > maxArchiveBytes {
			return fmt.Errorf("backup exceeds 2 GiB (%d bytes so far). Review release retention before retrying", expected)
		}
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	m := Manifest{Format: Format, Version: version, Current: cur.ID, Files: map[string]File{}}
	var total int64
	for _, n := range names {
		f, e := os.Open(files[n])
		if e != nil {
			return e
		}
		st, e := f.Stat()
		if e != nil || !st.Mode().IsRegular() {
			f.Close()
			return fmt.Errorf("invalid source file")
		}
		meta, e := digest(f)
		f.Close()
		if e != nil {
			return e
		}
		total += meta.Size
		if total > maxArchiveBytes {
			return fmt.Errorf("backup exceeds size limit")
		}
		m.Files[n] = meta
	}
	manifest, e := json.MarshalIndent(m, "", "  ")
	if len(manifest) > 16<<20 {
		return fmt.Errorf("backup index exceeds 16 MiB. Review release retention before retrying")
	}
	if e != nil {
		return e
	}
	target, e := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	success := false
	defer func() {
		target.Close()
		if !success {
			os.Remove(out)
		}
	}()
	gz := gzip.NewWriter(target)
	tw := tar.NewWriter(gz)
	for _, n := range names {
		meta := m.Files[n]
		h := &tar.Header{Name: n, Mode: 0600, Size: meta.Size, Typeflag: tar.TypeReg, ModTime: time.Unix(0, 0)}
		if e = tw.WriteHeader(h); e != nil {
			return e
		}
		f, e := os.Open(files[n])
		if e != nil {
			return e
		}
		hash := sha256.New()
		_, e = io.Copy(io.MultiWriter(tw, hash), f)
		f.Close()
		if e != nil {
			return e
		}
		if hex.EncodeToString(hash.Sum(nil)) != meta.SHA256 {
			return fmt.Errorf("source changed during backup")
		}
	}
	if e = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0600, Size: int64(len(manifest)), Typeflag: tar.TypeReg}); e != nil {
		return e
	}
	if _, e = tw.Write(manifest); e != nil {
		return e
	}
	if e = tw.Close(); e != nil {
		return e
	}
	if e = gz.Close(); e != nil {
		return e
	}
	if e = target.Sync(); e != nil {
		return e
	}
	if e = target.Close(); e != nil {
		return e
	}
	success = true
	return nil
}

// Restore creates a new directory and removes only that directory on failure.
func Restore(archive, into string) error {
	f, e := os.Open(archive)
	if e != nil {
		return e
	}
	defer f.Close()
	return RestoreReader(f, into)
}

// RestoreReader validates an uploaded archive using the same checks as the CLI.
func RestoreReader(f io.Reader, into string) error {
	gz, e := gzip.NewReader(f)
	if e != nil {
		return e
	}
	defer gz.Close()
	if e = os.MkdirAll(filepath.Dir(into), 0700); e != nil {
		return e
	}
	if e = os.Mkdir(into, 0700); e != nil {
		return fmt.Errorf("restore requires a new directory: %w", e)
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(into)
		}
	}()
	tr := tar.NewReader(gz)
	actual := map[string]File{}
	var manifest []byte
	var total int64
	for {
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if h.Typeflag != tar.TypeReg || h.Size < 0 {
			return fmt.Errorf("only regular files are allowed")
		}
		if h.Name == "manifest.json" {
			if manifest != nil || h.Size > 16<<20 {
				return fmt.Errorf("invalid manifest")
			}
			manifest, e = io.ReadAll(tr)
			if e != nil {
				return e
			}
			continue
		}
		if !allowed(h.Name) {
			return fmt.Errorf("unsafe archive path")
		}
		if _, ok := actual[h.Name]; ok {
			return fmt.Errorf("duplicate archive path")
		}
		if len(actual) >= maxFiles || h.Size > maxArchiveBytes-total {
			return fmt.Errorf("archive exceeds limits")
		}
		total += h.Size
		dest := filepath.Join(into, filepath.FromSlash(h.Name))
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			return e
		}
		out, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		hash := sha256.New()
		n, err := io.Copy(io.MultiWriter(out, hash), tr)
		ce := out.Close()
		if err != nil {
			return err
		}
		if ce != nil {
			return ce
		}
		if n != h.Size {
			return fmt.Errorf("truncated archive")
		}
		actual[h.Name] = File{n, hex.EncodeToString(hash.Sum(nil))}
	}
	tail, e := io.ReadAll(io.LimitReader(gz, 1025))
	if e != nil {
		return e
	}
	if len(tail) != 0 {
		return fmt.Errorf("trailing archive data")
	}
	var m Manifest
	if manifest == nil || json.Unmarshal(manifest, &m) != nil || m.Format != Format || len(m.Files) != len(actual) {
		return fmt.Errorf("invalid backup manifest")
	}
	for n, meta := range actual {
		if m.Files[n] != meta {
			return fmt.Errorf("checksum mismatch: %s", n)
		}
	}
	if _, ok := actual["config.toml"]; !ok {
		return fmt.Errorf("missing config")
	}
	if _, ok := actual["private/ezink.db"]; !ok {
		return fmt.Errorf("missing database")
	}
	cfg, e := config.Load(into)
	if e != nil {
		return e
	}
	s, e := store.Open(into)
	if e != nil {
		return e
	}
	defer s.Close()
	if e = media.VerifySources(s); e != nil {
		return fmt.Errorf("restored media: %w", e)
	}
	if e = media.Backfill(s); e != nil {
		return fmt.Errorf("restored media: %w", e)
	}
	if _, e = s.DB.Exec("DELETE FROM sessions"); e != nil {
		return e
	}
	var active string
	if e = s.DB.QueryRow("SELECT id FROM releases WHERE status='active'").Scan(&active); e != nil || active != m.Current {
		return fmt.Errorf("backup release pointer does not match the database")
	}
	p := publish.Publisher{Store: s, Dir: into, BaseURL: cfg.BaseURL}
	original, e := p.ReadManifest(m.Current, true)
	if e != nil {
		return e
	}
	if e = os.Symlink("releases/"+m.Current+"/public", filepath.Join(into, "current")); e != nil {
		return e
	}
	if e = p.Recover(); e != nil {
		return e
	}
	// Reconstruct from source rather than trusting derived page-cache entries
	// contained in the archive we are validating.
	rebuilt, e := p.Build(publish.Change{Full: true})
	if e != nil {
		return fmt.Errorf("restored build: %w", e)
	}
	// Older releases have no render_version. Their files were already verified
	// above. Compare the published snapshot across render versions, then validate
	// the new build normally. Same-version restores also require byte equality.
	// Site settings can include unused categories deleted after publication.
	// Only omit a missing name if neither a category nor a revision refers to it.
	expectedNames := make(map[int64]string, len(original.Categories))
	for id, name := range original.Categories {
		if _, ok := rebuilt.Categories[id]; !ok {
			var present bool
			if e = s.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM categories WHERE id=?)
 OR EXISTS(SELECT 1 FROM revision_categories WHERE category_id=?)`, id, id).Scan(&present); e != nil {
				return e
			}
			if !present {
				continue
			}
		}
		expectedNames[id] = name
	}
	if !reflect.DeepEqual(rebuilt.Pointers, original.Pointers) || !reflect.DeepEqual(rebuilt.Site, original.Site) || !reflect.DeepEqual(rebuilt.Categories, expectedNames) {
		return fmt.Errorf("restored published snapshot differs")
	}
	if original.RenderVersion != rebuilt.RenderVersion {
		success = true
		return nil
	}
	if len(rebuilt.Files) != len(original.Files) {
		return fmt.Errorf("restored output differs from backup")
	}
	for n, h := range original.Files {
		if rebuilt.Files[n] != h {
			return fmt.Errorf("restored output differs: %s", n)
		}
	}
	success = true
	return nil
}
