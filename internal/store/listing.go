package store

import (
	"fmt"
	"strings"
)

type Listing struct {
	ID, Revision                       int64
	PublicID, Published                int64
	Title, Kind, Status, Updated, Slug string
	ReferenceTitles                    string
}

type Filter struct {
	Kind, Search, Status, Sort string
	Offset, Limit              int
	Trash                      bool
}

// Only read the current revision's metadata. A single extra row indicates
// whether the next page exists without counting the entire result set.
func (s *Store) ListContent(f Filter) ([]Listing, error) {
	query := `SELECT c.id,r.id,r.title,c.kind,
 CASE WHEN c.published_revision IS NULL THEN 'Draft'
 WHEN c.published_revision=r.id THEN 'Published' ELSE 'Modified' END AS state,
 r.created, r.slug,c.public_id,coalesce(c.published_revision,0) FROM content c JOIN revisions r ON r.id=c.current_revision
	WHERE c.deleted_at IS NULL`
	if f.Trash {
		query = strings.Replace(query, "c.deleted_at IS NULL", "c.deleted_at IS NOT NULL", 1)
		query = strings.Replace(query, "r.created, r.slug", "c.deleted_at, r.slug", 1)
	}
	var args []any
	if f.Kind != "all" {
		query += " AND c.kind=?"
		args = append(args, f.Kind)
	}
	// Avoid evaluating lower(title) for every row on the unfiltered dashboard.
	if f.Search != "" {
		query += " AND instr(lower(r.title),lower(?))>0"
		args = append(args, f.Search)
	}
	switch f.Status {
	case "Draft":
		query += " AND c.published_revision IS NULL"
	case "Published":
		query += " AND c.published_revision=r.id"
	case "Modified":
		query += " AND c.published_revision IS NOT NULL AND c.published_revision<>r.id"
	case "writing":
		query += " AND (c.published_revision IS NULL OR c.published_revision<>c.current_revision)"
	}
	switch f.Sort {
	case "oldest":
		query += " ORDER BY r.created ASC,r.id ASC"
	case "date":
		query += " ORDER BY r.date DESC,r.id DESC"
	default:
		query += " ORDER BY r.created DESC,r.id DESC"
	}
	if f.Trash {
		query = strings.Replace(query, "ORDER BY r.created", "ORDER BY c.deleted_at", 1)
	}
	rows, e := s.DB.Query(query+" LIMIT ? OFFSET ?", append(args, f.Limit, f.Offset)...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var items []Listing
	for rows.Next() {
		var item Listing
		if e = rows.Scan(&item.ID, &item.Revision, &item.Title, &item.Kind, &item.Status, &item.Updated, &item.Slug, &item.PublicID, &item.Published); e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Store) RestoreTrash(id, baseline int64) error {
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var slug, kind string
	if e = tx.QueryRow(`SELECT r.slug,c.kind FROM content c JOIN revisions r ON r.id=c.current_revision
 WHERE c.id=? AND c.deleted_at IS NOT NULL AND r.id=? AND c.published_revision IS NULL`, id, baseline).Scan(&slug, &kind); e != nil {
		return e
	}
	var exists bool
	if e = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM content c JOIN revisions r
 ON r.id IN (c.current_revision,c.published_revision) WHERE c.kind=? AND c.deleted_at IS NULL AND r.slug=?)`, kind, slug).Scan(&exists); e != nil {
		return e
	}
	if exists {
		return fmt.Errorf("The slug %q is in use. Change the conflicting slug before restoring this draft.", slug)
	}
	if _, e = tx.Exec("UPDATE content SET deleted_at=NULL WHERE id=?", id); e != nil {
		return e
	}
	return tx.Commit()
}

func (s *Store) RevisionList(id int64, offset, limit int) ([]Revision, error) {
	rows, e := s.DB.Query("SELECT id,title,created FROM revisions WHERE content_id=? ORDER BY id DESC LIMIT ? OFFSET ?", id, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var revisions []Revision
	for rows.Next() {
		var r Revision
		if e = rows.Scan(&r.ID, &r.Title, &r.Created); e != nil {
			return nil, e
		}
		revisions = append(revisions, r)
	}
	return revisions, rows.Err()
}

type ImageInfo struct {
	Media
	MediaUsage
	Created                  string
	Size                     int64
	SizeLabel                string
	DisplayName, Description string
}

type MediaUsage struct {
	Referenced bool
	Imported   bool
}

const mediaUsageColumns = `EXISTS(SELECT 1 FROM revision_media WHERE media_id=m.id),
 EXISTS(SELECT 1 FROM source_media WHERE media_id=m.id)`

func (s *Store) MediaUsage(id string) (MediaUsage, error) {
	var usage MediaUsage
	e := s.DB.QueryRow(`SELECT `+mediaUsageColumns+` FROM media m WHERE m.id=?`, id).Scan(&usage.Referenced, &usage.Imported)
	return usage, e
}

func (s *Store) Images(search string, offset, limit int) ([]ImageInfo, error) {
	result, e := s.MediaPage(MediaFilter{Search: search, Offset: offset, Limit: limit})
	return result.Images, e
}

func (s *Store) References(id string) ([]Listing, error) {
	rows, e := s.DB.Query(`SELECT c.id, r.title,c.kind,
 CASE WHEN c.deleted_at IS NOT NULL THEN 'In trash' ELSE
 trim((CASE WHEN max(rm.revision_id=c.published_revision) THEN 'Published · ' ELSE '' END) ||
      (CASE WHEN max(rm.revision_id=c.current_revision AND (c.published_revision IS NULL OR c.current_revision<>c.published_revision)) THEN 'Draft · ' ELSE '' END) ||
      (CASE WHEN max(rm.revision_id<>c.current_revision AND (c.published_revision IS NULL OR rm.revision_id<>c.published_revision)) THEN 'History · ' ELSE '' END),' ·') END,group_concat(DISTINCT old.title)
 FROM revision_media rm JOIN revisions old ON old.id=rm.revision_id JOIN content c ON c.id=old.content_id
 JOIN revisions r ON r.id=c.current_revision WHERE rm.media_id=? GROUP BY c.id ORDER BY c.id DESC`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var items []Listing
	for rows.Next() {
		var item Listing
		if e = rows.Scan(&item.ID, &item.Title, &item.Kind, &item.Status, &item.ReferenceTitles); e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
