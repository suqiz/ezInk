package store

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

type Media struct {
	ID, Original, Storage, MIME, Digest string
	Width, Height                       int
	OriginalAvailable                   bool
}
type Variant struct {
	Role                  string
	Width, Height         int
	MIME, Digest, Storage string
}

var mediaHex = regexp.MustCompile("^[a-f0-9]+$")

func (m Media) validate() error {
	if len(m.ID) != 32 || len(m.Digest) != 64 || !mediaHex.MatchString(m.ID) || !mediaHex.MatchString(m.Digest) {
		return fmt.Errorf("invalid media metadata")
	}
	ext := ".jpg"
	if m.MIME == "image/png" {
		ext = ".png"
	} else if m.MIME != "image/jpeg" {
		return fmt.Errorf("invalid media type")
	}
	if m.Storage != m.ID+"-"+m.Digest+ext {
		return fmt.Errorf("invalid media storage key")
	}
	return nil
}
func (v Variant) valid(id string) bool {
	ext := ".jpg"
	if v.MIME == "image/png" {
		ext = ".png"
	} else if v.MIME != "image/jpeg" {
		return false
	}
	return (v.Role == "body" || v.Role == "thumb") && v.Width > 0 && v.Height > 0 && len(v.Digest) == 64 && mediaHex.MatchString(v.Digest) && v.Storage == "v-"+id+"-"+v.Digest+ext && !strings.ContainsAny(id, "/\\")
}
func (s *Store) AddMedia(m Media) error { return s.AddMediaWithVariants(m, -1, nil) }

// AddMediaWithVariants publishes all metadata together after the files are ready.
func (s *Store) AddMediaWithVariants(m Media, size int64, vs []Variant) error {
	if e := m.validate(); e != nil {
		return e
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO media(id,original,storage,mime,width,height,digest,original_available) VALUES(?,?,?,?,?,?,?,?)", m.ID, m.Original, m.Storage, m.MIME, m.Width, m.Height, m.Digest, m.OriginalAvailable); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO media_uploads(id,created) VALUES(?,?)", m.ID, Now()); e != nil {
		return e
	}
	if size >= 0 {
		if _, e = tx.Exec("INSERT INTO media_library(media_id,source_bytes) VALUES(?,?)", m.ID, size); e != nil {
			return e
		}
	}
	return commitVariants(tx, m.ID, vs)
}
func scanMedia(scan func(...any) error) (Media, error) {
	var m Media
	e := scan(&m.ID, &m.Original, &m.Storage, &m.MIME, &m.Width, &m.Height, &m.Digest, &m.OriginalAvailable)
	if e != nil {
		return m, e
	}
	return m, m.validate()
}

const mediaColumns = "id,original,storage,mime,width,height,digest,original_available"

func (s *Store) Media(id string) (Media, error) {
	return scanMedia(s.DB.QueryRow("SELECT "+mediaColumns+" FROM media WHERE id=?", id).Scan)
}
func (s *Store) MediaList() ([]Media, error) {
	rows, e := s.DB.Query("SELECT " + mediaColumns + " FROM media ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Media
	for rows.Next() {
		m, e := scanMedia(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
func (s *Store) Variants(id string) ([]Variant, error) {
	rows, e := s.DB.Query("SELECT role,width,height,mime,digest,storage FROM media_variants WHERE media_id=? ORDER BY role,width", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Variant
	for rows.Next() {
		var v Variant
		if e = rows.Scan(&v.Role, &v.Width, &v.Height, &v.MIME, &v.Digest, &v.Storage); e != nil {
			return nil, e
		}
		if !v.valid(id) {
			return nil, fmt.Errorf("invalid media variant")
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
func (s *Store) SetVariants(id string, vs []Variant) error {
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("DELETE FROM media_variants WHERE media_id=?", id); e != nil {
		return e
	}
	return commitVariants(tx, id, vs)
}
func commitVariants(tx *sql.Tx, id string, vs []Variant) error {
	for _, v := range vs {
		if !v.valid(id) {
			return fmt.Errorf("invalid media variant")
		}
	}
	for _, v := range vs {
		if _, e := tx.Exec("INSERT INTO media_variants VALUES(?,?,?,?,?,?,?)", id, v.Role, v.Width, v.Height, v.MIME, v.Digest, v.Storage); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func (s *Store) DeleteMedia(id string) error {
	_, e := s.DB.Exec("DELETE FROM media WHERE id=?", id)
	return e
}

func (s *Store) DuplicateMedia(digest string) ([]Media, error) {
	rows, e := s.DB.Query("SELECT "+mediaColumns+" FROM media WHERE digest=? AND original_available=1 ORDER BY id", digest)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Media
	for rows.Next() {
		m, e := scanMedia(rows.Scan)
		if e != nil {
			return nil, e
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) SaveMediaMetadata(id, name, description string) error {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if utf8.RuneCountInString(name) > 120 {
		return fmt.Errorf("Display name must be at most 120 characters.")
	}
	if utf8.RuneCountInString(description) > 1000 {
		return fmt.Errorf("Description must be at most 1000 characters.")
	}
	if strings.ContainsAny(name, "\r\n\x00") || strings.ContainsRune(description, '\x00') {
		return fmt.Errorf("Invalid text.")
	}
	res, e := s.DB.Exec(`INSERT INTO media_library(media_id,display_name,description)
 SELECT id,?,? FROM media WHERE id=? ON CONFLICT(media_id) DO UPDATE SET display_name=excluded.display_name,description=excluded.description`, name, description, id)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
