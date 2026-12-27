package media

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"ezink/internal/store"
)

// BackfillSizes verifies each source before recording its size. Each update
// commits independently, so an interrupted run resumes at the next unknown.
func BackfillSizes(s *store.Store) error {
	rows, e := s.DB.Query(`SELECT m.id,m.storage,m.digest FROM media m LEFT JOIN media_library l ON l.media_id=m.id WHERE l.source_bytes IS NULL ORDER BY m.id`)
	if e != nil {
		return e
	}
	type source struct{ id, storage, digest string }
	var pending []source
	for rows.Next() {
		var v source
		if e = rows.Scan(&v.id, &v.storage, &v.digest); e != nil {
			rows.Close()
			return e
		}
		pending = append(pending, v)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	for _, v := range pending {
		m, e := s.Media(v.id)
		if e != nil {
			return e
		}
		path := filepath.Join(s.Dir, "private", "media", m.Storage)
		st, e := os.Lstat(path)
		if e != nil {
			return fmt.Errorf("media %s source unavailable", v.id)
		}
		if !st.Mode().IsRegular() {
			return fmt.Errorf("media %s source is not a regular file", v.id)
		}
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		h := sha256.New()
		n, e := io.Copy(h, f)
		ce := f.Close()
		if e != nil {
			return e
		}
		if ce != nil {
			return ce
		}
		if hex.EncodeToString(h.Sum(nil)) != v.digest {
			return fmt.Errorf("media %s source digest mismatch", v.id)
		}
		if _, e = s.DB.Exec(`INSERT INTO media_library(media_id,source_bytes) VALUES(?,?) ON CONFLICT(media_id) DO UPDATE SET source_bytes=excluded.source_bytes`, v.id, n); e != nil {
			return e
		}
	}
	return nil
}
