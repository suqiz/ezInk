package store

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// MediaFilter is shared by the administration list and the editor library.
type MediaFilter struct {
	Search, Usage, Month, Type, Collection, Sort string
	Location                                     *time.Location
	Recent                                       bool
	IDs                                          []string
	Offset, Limit                                int
}

type MediaResult struct {
	Images             []ImageInfo
	All, InUse, Unused int
}

func monthBounds(month string, loc *time.Location) (string, string, error) {
	if loc == nil {
		loc = time.UTC
	}
	t, e := time.ParseInLocation("2006-01", month, loc)
	if e != nil || t.Format("2006-01") != month {
		return "", "", fmt.Errorf("invalid month")
	}
	// Stored timestamps are UTC RFC3339Nano. A seconds-only prefix also
	// includes fractional timestamps at the lower boundary.
	return t.UTC().Format("2006-01-02T15:04:05"), t.AddDate(0, 1, 0).UTC().Format("2006-01-02T15:04:05"), nil
}

func mediaConditions(f MediaFilter, usage bool) (string, []any, error) {
	where := " WHERE 1=1"
	var args []any
	q := strings.TrimSpace(f.Search)
	if len(q) > 512 {
		return "", nil, fmt.Errorf("search is too long")
	}
	if q != "" {
		where += ` AND (instr(lower(m.original),lower(?))>0 OR instr(lower(coalesce(l.display_name,'')),lower(?))>0
   OR instr(lower(coalesce(l.description,'')),lower(?))>0 OR EXISTS(
    SELECT 1 FROM revision_media rm JOIN revisions rv ON rv.id=rm.revision_id
    JOIN content c ON c.id=rv.content_id LEFT JOIN revisions cur ON cur.id=c.current_revision
    WHERE rm.media_id=m.id AND (instr(lower(rv.title),lower(?))>0 OR instr(lower(coalesce(cur.title,'')),lower(?))>0)))`
		for i := 0; i < 5; i++ {
			args = append(args, q)
		}
	}
	if f.Month != "" && f.Month != "unknown" {
		lo, hi, e := monthBounds(f.Month, f.Location)
		if e != nil {
			return "", nil, e
		}
		where += " AND u.created>=? AND u.created<?"
		args = append(args, lo, hi)
	} else if f.Month == "unknown" {
		where += " AND u.created IS NULL"
	}
	if f.Recent {
		cutoff := time.Now().UTC().AddDate(0, 0, -30)
		where += " AND u.created>=? AND rtrim(u.created,'Z')>=?"
		args = append(args, cutoff.Format("2006-01-02T15:04:05"), strings.TrimSuffix(cutoff.Format(time.RFC3339Nano), "Z"))
	}
	switch f.Type {
	case "", "all":
	case "jpeg", "png":
		where += " AND m.mime=?"
		args = append(args, "image/"+f.Type)
	default:
		return "", nil, fmt.Errorf("invalid image type")
	}
	if f.Collection != "" && f.Collection != "all" {
		if f.Collection == "uncategorized" {
			where += " AND NOT EXISTS(SELECT 1 FROM collection_media cm WHERE cm.media_id=m.id)"
		} else {
			where += " AND EXISTS(SELECT 1 FROM collection_media cm WHERE cm.media_id=m.id AND cm.collection_id=?)"
			args = append(args, f.Collection)
		}
	}
	if f.IDs != nil {
		if len(f.IDs) > 100 {
			return "", nil, fmt.Errorf("too many image IDs")
		}
		if len(f.IDs) == 0 {
			where += " AND 0"
		} else {
			where += " AND m.id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(f.IDs)), ",") + ")"
			for _, id := range f.IDs {
				args = append(args, id)
			}
		}
	}
	if usage {
		switch f.Usage {
		case "", "all":
		case "in-use":
			where += " AND (EXISTS(SELECT 1 FROM revision_media WHERE media_id=m.id) OR EXISTS(SELECT 1 FROM source_media WHERE media_id=m.id))"
		case "unused":
			where += " AND NOT EXISTS(SELECT 1 FROM revision_media WHERE media_id=m.id) AND NOT EXISTS(SELECT 1 FROM source_media WHERE media_id=m.id)"
		default:
			return "", nil, fmt.Errorf("invalid usage")
		}
	}
	return where, args, nil
}

const mediaFrom = ` FROM media m LEFT JOIN media_uploads u ON u.id=m.id LEFT JOIN media_library l ON l.media_id=m.id`

func (s *Store) QueryMedia(f MediaFilter) (MediaResult, error) {
	var out MediaResult
	where, args, e := mediaConditions(f, false)
	if e != nil {
		return out, e
	}
	e = s.DB.QueryRow(`SELECT count(*),coalesce(sum(CASE WHEN EXISTS(SELECT 1 FROM revision_media WHERE media_id=m.id)
 OR EXISTS(SELECT 1 FROM source_media WHERE media_id=m.id) THEN 1 ELSE 0 END),0)`+mediaFrom+where, args...).Scan(&out.All, &out.InUse)
	if e != nil {
		return out, e
	}
	out.Unused = out.All - out.InUse
	page, e := s.MediaPage(f)
	out.Images = page.Images
	return out, e
}

// MediaPage skips facet counts for the picker and detail view.
func (s *Store) MediaPage(f MediaFilter) (MediaResult, error) {
	var out MediaResult
	where, args, e := mediaConditions(f, true)
	if e != nil {
		return out, e
	}
	order := ""
	switch f.Sort {
	case "", "newest":
		order = "u.created IS NULL, rtrim(u.created,'Z') DESC,m.id ASC"
	case "oldest":
		order = "u.created IS NULL, rtrim(u.created,'Z') ASC,m.id ASC"
	case "largest":
		order = "l.source_bytes IS NULL,l.source_bytes DESC,m.id ASC"
	case "smallest":
		order = "l.source_bytes IS NULL,l.source_bytes ASC,m.id ASC"
	default:
		return out, fmt.Errorf("invalid sort")
	}
	if f.Offset < 0 || f.Limit < 1 || f.Limit > 1000 {
		return out, fmt.Errorf("invalid pagination")
	}
	rows, e := s.DB.Query(`SELECT m.id,m.original,m.storage,m.mime,m.width,m.height,m.digest,m.original_available,
 coalesce(u.created,''),`+mediaUsageColumns+`,coalesce(l.display_name,''),coalesce(l.description,''),coalesce(l.source_bytes,-1)`+
		mediaFrom+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(args, f.Limit, f.Offset)...)
	if e != nil {
		return out, e
	}
	for rows.Next() {
		var m ImageInfo
		if e = rows.Scan(&m.ID, &m.Original, &m.Storage, &m.MIME, &m.Width, &m.Height, &m.Digest, &m.OriginalAvailable, &m.Created, &m.Referenced, &m.Imported, &m.DisplayName, &m.Description, &m.Size); e != nil {
			rows.Close()
			return out, e
		}
		if e = m.validate(); e != nil {
			rows.Close()
			return out, e
		}
		out.Images = append(out.Images, m)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return out, e
	}
	return out, nil
}

// Months returns only months with recorded upload times in the site timezone.
func (s *Store) MediaMonths(loc *time.Location) ([]string, error) {
	if loc == nil {
		loc = time.UTC
	}
	rows, e := s.DB.Query("SELECT DISTINCT substr(created,1,7) FROM media_uploads ORDER BY 1 DESC")
	if e != nil {
		return nil, e
	}
	candidates := map[string]bool{}
	for rows.Next() {
		var m string
		if e = rows.Scan(&m); e != nil {
			rows.Close()
			return nil, e
		}
		t, err := time.Parse("2006-01", m)
		if err != nil {
			continue
		}
		for _, d := range []int{-1, 0, 1} {
			candidates[t.AddDate(0, d, 0).Format("2006-01")] = true
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	var months []string
	for m := range candidates {
		lo, hi, err := monthBounds(m, loc)
		if err != nil {
			continue
		}
		var exists bool
		if e = s.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM media_uploads WHERE created>=? AND created<?)", lo, hi).Scan(&exists); e != nil {
			return nil, e
		}
		if exists {
			months = append(months, m)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(months)))
	return months, nil
}
