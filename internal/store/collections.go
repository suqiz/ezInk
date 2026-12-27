package store

import (
	"database/sql"
	"fmt"
	"strings"
	"unicode/utf8"
)

type Collection struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (s *Store) Collections() ([]Collection, error) {
	rows, e := s.DB.Query(`SELECT c.id,c.name,count(cm.media_id) FROM collections c
 LEFT JOIN collection_media cm ON cm.collection_id=c.id GROUP BY c.id ORDER BY c.name,c.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		var c Collection
		if e = rows.Scan(&c.ID, &c.Name, &c.Count); e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveCollection(id int64, name string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 || strings.ContainsAny(name, "\r\n\x00") {
		return 0, fmt.Errorf("Collection name is required and must be at most 80 characters.")
	}
	var e error
	if id == 0 {
		var res interface{ LastInsertId() (int64, error) }
		res, e = s.DB.Exec("INSERT INTO collections(name) VALUES(?)", name)
		if e == nil {
			return res.LastInsertId()
		}
	} else {
		res, err := s.DB.Exec("UPDATE collections SET name=? WHERE id=?", name, id)
		e = err
		if e == nil {
			n, _ := res.RowsAffected()
			if n == 0 {
				return 0, ErrNotFound
			}
			return id, nil
		}
	}
	if strings.Contains(strings.ToLower(e.Error()), "unique") {
		return 0, fmt.Errorf("A collection with that name already exists.")
	}
	return 0, e
}

func (s *Store) DeleteCollection(id int64) error {
	res, e := s.DB.Exec("DELETE FROM collections WHERE id=?", id)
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

func (s *Store) MediaCollections(id string) ([]int64, error) {
	rows, e := s.DB.Query("SELECT collection_id FROM collection_media WHERE media_id=? ORDER BY collection_id", id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var n int64
		if e = rows.Scan(&n); e != nil {
			return nil, e
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) SetMediaCollections(id string, ids []int64) error {
	if len(ids) > 100 {
		return fmt.Errorf("Too many collections.")
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var exists bool
	if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM media WHERE id=?)", id).Scan(&exists); e != nil {
		return e
	}
	if !exists {
		return ErrNotFound
	}
	for _, n := range ids {
		if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM collections WHERE id=?)", n).Scan(&exists); e != nil {
			return e
		}
		if !exists {
			return fmt.Errorf("Collection no longer exists.")
		}
	}
	if _, e = tx.Exec("DELETE FROM collection_media WHERE media_id=?", id); e != nil {
		return e
	}
	for _, n := range ids {
		if _, e = tx.Exec("INSERT OR IGNORE INTO collection_media VALUES(?,?)", n, id); e != nil {
			return e
		}
	}
	return tx.Commit()
}

func (s *Store) ChangeCollectionMembers(id int64, ids []string, add bool) error {
	if len(ids) == 0 || len(ids) > 100 {
		return fmt.Errorf("Select between 1 and 100 images.")
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var exists bool
	if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM collections WHERE id=?)", id).Scan(&exists); e != nil {
		return e
	}
	if !exists {
		return fmt.Errorf("Collection no longer exists.")
	}
	for _, m := range ids {
		if len(m) != 32 || !mediaHex.MatchString(m) {
			return fmt.Errorf("Invalid image ID.")
		}
		if e = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM media WHERE id=?)", m).Scan(&exists); e != nil {
			return e
		}
		if !exists {
			return fmt.Errorf("An image no longer exists.")
		}
	}
	for _, m := range ids {
		if add {
			_, e = tx.Exec("INSERT OR IGNORE INTO collection_media VALUES(?,?)", id, m)
		} else {
			_, e = tx.Exec("DELETE FROM collection_media WHERE collection_id=? AND media_id=?", id, m)
		}
		if e != nil {
			return e
		}
	}
	return tx.Commit()
}

type LibraryEntry struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Description string  `json:"description"`
	Collections []int64 `json:"collections"`
}

func (s *Store) LibraryEntries() ([]LibraryEntry, error) {
	rows, e := s.DB.Query(`SELECT m.id,coalesce(l.display_name,''),coalesce(l.description,''),cm.collection_id
 FROM media m LEFT JOIN media_library l ON l.media_id=m.id
 LEFT JOIN collection_media cm ON cm.media_id=m.id ORDER BY m.id,cm.collection_id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []LibraryEntry{}
	for rows.Next() {
		var id, name, description string
		var collection sql.NullInt64
		if e = rows.Scan(&id, &name, &description, &collection); e != nil {
			return nil, e
		}
		if len(out) == 0 || out[len(out)-1].ID != id {
			out = append(out, LibraryEntry{id, name, description, []int64{}})
		}
		if collection.Valid {
			out[len(out)-1].Collections = append(out[len(out)-1].Collections, collection.Int64)
		}
	}
	return out, rows.Err()
}
