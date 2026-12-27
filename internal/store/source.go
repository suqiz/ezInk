package store

import (
	"database/sql"
	"fmt"
)

func mapSource(tx *sql.Tx, src Source, id, rev int64) error {
	_, e := tx.Exec("INSERT INTO source_map(source,kind,source_id,content_id,digest,baseline) VALUES(?,?,?,?,?,?) ON CONFLICT(source,kind,source_id) DO UPDATE SET digest=excluded.digest,baseline=excluded.baseline", src.Source, src.Kind, src.ID, id, src.Digest, rev)
	return e
}

type Mapping struct {
	ContentID, Baseline int64
	Digest              string
}

func (s *Store) SourceMapping(src Source) (Mapping, error) {
	var m Mapping
	e := s.DB.QueryRow("SELECT content_id,baseline,digest FROM source_map WHERE source=? AND kind=? AND source_id=?", src.Source, src.Kind, src.ID).Scan(&m.ContentID, &m.Baseline, &m.Digest)
	return m, e
}
func (s *Store) PublicIDExists(id int64) (bool, error) {
	var n int
	e := s.DB.QueryRow("SELECT count(*) FROM content WHERE public_id=?", id).Scan(&n)
	return n != 0, e
}
func (s *Store) SourceMedia(source, id string) (string, string, error) {
	var digest, mid string
	e := s.DB.QueryRow("SELECT digest,media_id FROM source_media WHERE source=? AND source_id=?", source, id).Scan(&digest, &mid)
	return digest, mid, e
}
func (s *Store) MapSourceMedia(source, id, digest, mid string) error {
	if mid == "" {
		return fmt.Errorf("missing media id")
	}
	_, e := s.DB.Exec("INSERT INTO source_media VALUES(?,?,?,?) ON CONFLICT(source,source_id) DO UPDATE SET digest=excluded.digest,media_id=excluded.media_id", source, id, digest, mid)
	return e
}
