package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
)

// RevisionsForPublish reads exactly the requested content/revision pairs in a
// consistent SQLite snapshot. Batches stay below SQLite's parameter limit and
// categories retain the same slug order as Revision.
func (s *Store) RevisionsForPublish(pointers map[int64]int64) ([]Revision, error) {
	if len(pointers) == 0 {
		return nil, nil
	}
	ids := make([]int64, 0, len(pointers))
	for _, id := range pointers {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	result := make([]Revision, 0, len(ids))
	index := make(map[int64]int, len(ids))
	const batchSize = 400
	for start := 0; start < len(ids); start += batchSize {
		end := start + batchSize
		if end > len(ids) {
			end = len(ids)
		}
		args := make([]any, end-start)
		for i, id := range ids[start:end] {
			args[i] = id
		}
		marks := strings.TrimRight(strings.Repeat("?,", len(args)), ",")
		rows, e := tx.Query(`SELECT r.id,r.content_id,c.public_id,c.kind,r.title,r.slug,r.body,r.summary,r.language,r.date,r.created,coalesce(c.current_revision,0),coalesce(c.published_revision,0) FROM revisions r JOIN content c ON c.id=r.content_id WHERE r.id IN (`+marks+`)`, args...)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var r Revision
			if e = rows.Scan(&r.ID, &r.ContentID, &r.PublicID, &r.Kind, &r.Title, &r.Slug, &r.Body, &r.Summary, &r.Language, &r.Date, &r.Created, &r.Current, &r.Published); e != nil {
				rows.Close()
				return nil, e
			}
			if pointers[r.ContentID] != r.ID {
				rows.Close()
				return nil, fmt.Errorf("invalid publish revision %d", r.ID)
			}
			index[r.ID] = len(result)
			result = append(result, r)
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return nil, e
		}
		if e = rows.Close(); e != nil {
			return nil, e
		}
		rows, e = tx.Query(`SELECT rc.revision_id,c.id,c.slug,c.name,coalesce(c.published_name,'') FROM categories c JOIN revision_categories rc ON rc.category_id=c.id WHERE rc.revision_id IN (`+marks+`) ORDER BY c.slug`, args...)
		if e != nil {
			return nil, e
		}
		for rows.Next() {
			var id int64
			var c Category
			if e = rows.Scan(&id, &c.ID, &c.Slug, &c.Name, &c.PublishedName); e != nil {
				rows.Close()
				return nil, e
			}
			i, ok := index[id]
			if !ok {
				rows.Close()
				return nil, fmt.Errorf("missing revision %d", id)
			}
			result[i].Categories = append(result[i].Categories, c)
		}
		if e = rows.Err(); e != nil {
			rows.Close()
			return nil, e
		}
		if e = rows.Close(); e != nil {
			return nil, e
		}
	}
	if len(result) != len(pointers) {
		return nil, sql.ErrNoRows
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}
