package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"ezink/internal/store"
)

// ExportMarkdown writes a portable, private copy into a new directory.
// The caller holds the instance lock.
func ExportMarkdown(s *store.Store, out string) error {
	if e := outside(s.Dir, out); e != nil {
		return e
	}
	if e := os.MkdirAll(filepath.Dir(out), 0700); e != nil {
		return e
	}
	if e := os.Mkdir(out, 0700); e != nil {
		return fmt.Errorf("export requires a new directory: %w", e)
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(out)
		}
	}()
	write := func(name string, b []byte) error {
		p := filepath.Join(out, filepath.FromSlash(name))
		if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
			return e
		}
		f, e := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(b)
		ce := f.Close()
		if e != nil {
			return e
		}
		return ce
	}
	contents, e := s.Contents()
	if e != nil {
		return e
	}
	for _, c := range contents {
		rev, e := s.Revision(c.Current)
		if e != nil {
			return e
		}
		page := fmt.Sprintf("posts/%d.md", c.PublicID)
		if c.Kind == "page" {
			page = fmt.Sprintf("pages/%d-%s.md", c.PublicID, rev.Slug)
		}
		markdown := func(r store.Revision) ([]byte, error) {
			meta := map[string]any{"id": r.PublicID, "content_id": r.ContentID, "revision": r.ID, "published_revision": r.Published, "kind": r.Kind, "title": r.Title, "slug": r.Slug, "summary": r.Summary, "language": r.Language, "date": r.Date, "created": r.Created, "categories": r.Categories}
			b, e := json.MarshalIndent(meta, "", "  ")
			if e != nil {
				return nil, e
			}
			return []byte("---\n" + string(b) + "\n---\n\n" + r.Body + "\n"), nil
		}
		b, e := markdown(rev)
		if e != nil {
			return e
		}
		if e = write(page, b); e != nil {
			return e
		}
		ids, e := s.History(c.ID)
		if e != nil {
			return e
		}
		for _, id := range ids {
			r, e := s.Revision(id)
			if e != nil {
				return e
			}
			b, e := markdown(r)
			if e != nil {
				return e
			}
			if e = write(fmt.Sprintf("revisions/%d/%d.md", c.PublicID, id), b); e != nil {
				return e
			}
		}
	}
	media, e := s.MediaList()
	if e != nil {
		return e
	}
	for _, m := range media {
		f, e := os.Open(filepath.Join(s.Dir, "private", "media", m.Storage))
		if e != nil {
			return e
		}
		b, e := io.ReadAll(io.LimitReader(f, (128<<20)+1))
		f.Close()
		if e != nil {
			return e
		}
		hash := sha256.Sum256(b)
		if len(b) > 128<<20 || hex.EncodeToString(hash[:]) != m.Digest {
			return fmt.Errorf("invalid media digest")
		}
		if e = write("media/"+m.Storage, b); e != nil {
			return e
		}
	}
	draft, e := s.Site(false)
	if e != nil {
		return e
	}
	published, e := s.Site(true)
	if e != nil {
		return e
	}
	cats, e := s.Categories()
	if e != nil {
		return e
	}
	b, e := json.MarshalIndent(map[string]any{"format": 1, "settings_draft": draft, "settings_published": published, "categories": cats, "media": media}, "", "  ")
	if e != nil {
		return e
	}
	if e = write("site.json", b); e != nil {
		return e
	}
	entries, e := s.LibraryEntries()
	if e != nil {
		return e
	}
	collections, e := s.Collections()
	if e != nil {
		return e
	}
	library, e := json.MarshalIndent(map[string]any{"format": 1, "images": entries, "collections": collections}, "", "  ")
	if e != nil {
		return e
	}
	if e = write("media-library.json", library); e != nil {
		return e
	}
	success = true
	return nil
}
