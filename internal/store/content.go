package store

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Category struct {
	ID                        int64
	Slug, Name, PublishedName string
}
type Revision struct {
	ID, ContentID, PublicID                                   int64
	Kind, Title, Slug, Body, Summary, Language, Date, Created string
	Current, Published                                        int64
	Categories                                                []Category
}
type Content struct {
	ID, PublicID, Current, Published int64
	Kind                             string
}
type Input struct {
	Kind, Title, Slug, Body, Summary, Language, Date string
	Categories                                       []int64
	Baseline                                         int64
	AutoSlug, ForceRevision                          bool
}

var languagePattern = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

func ValidLanguage(s string) bool { return len(s) <= 32 && languagePattern.MatchString(s) }

var slugPattern = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")
var mediaPattern = regexp.MustCompile("media:([a-f0-9]{32})")
var reserved = map[string]bool{"admin": true, "archives": true, "assets": true, "media": true, "feed": true, "sitemap": true, "wp-sitemap": true, "healthz": true, "page": true, "index": true, "robots": true, "404": true}

func ValidSlug(s string) bool { return len(s) > 0 && len(s) <= 100 && slugPattern.MatchString(s) }

// GenerateSlug produces a URL-safe slug, including for titles without ASCII letters.
func GenerateSlug(title, kind string) string {
	var b strings.Builder
	separator := false
	for _, c := range title {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			if separator && b.Len() > 0 && b.Len() < 90 {
				b.WriteByte('-')
			}
			separator = false
			if b.Len() < 90 {
				b.WriteByte(byte(c))
			}
		} else {
			separator = true
		}
	}
	slug := strings.TrimRight(b.String(), "-")
	if slug == "" {
		h := fnv.New32a()
		h.Write([]byte(strings.TrimSpace(title)))
		slug = fmt.Sprintf("%s-%08x", kind, h.Sum32())
	}
	if kind == "page" && reserved[slug] {
		slug += "-page"
	}
	return slug
}
func (in Input) Validate() error {
	if in.Kind != "post" && in.Kind != "page" {
		return fmt.Errorf("invalid content type")
	}
	if strings.TrimSpace(in.Title) == "" || len(in.Title) > 500 {
		return fmt.Errorf("title is required and must be at most 500 bytes")
	}
	if in.Kind == "page" && len(in.Categories) > 0 {
		return fmt.Errorf("pages cannot have categories")
	}
	if !ValidSlug(in.Slug) {
		return fmt.Errorf("slug must use lowercase letters, numbers and single hyphens")
	}
	if in.Kind == "page" && reserved[in.Slug] {
		return fmt.Errorf("slug %q is reserved for the site", in.Slug)
	}
	if len(in.Body) > 4<<20 || len(in.Summary) > 2000 || len(in.Language) > 32 {
		return fmt.Errorf("content exceeds size limit")
	}
	if in.Language != "" && !ValidLanguage(in.Language) {
		return fmt.Errorf("invalid language tag")
	}
	if _, e := time.Parse(time.RFC3339, in.Date); e != nil {
		return fmt.Errorf("invalid publication date")
	}
	return nil
}
func (s *Store) Content(id int64) (Content, error) {
	var c Content
	e := s.DB.QueryRow("SELECT id,public_id,kind,coalesce(current_revision,0),coalesce(published_revision,0) FROM content WHERE id=? AND deleted_at IS NULL", id).Scan(&c.ID, &c.PublicID, &c.Kind, &c.Current, &c.Published)
	return c, e
}
func (s *Store) Contents() ([]Content, error) {
	rows, e := s.DB.Query("SELECT id,public_id,kind,coalesce(current_revision,0),coalesce(published_revision,0) FROM content WHERE deleted_at IS NULL ORDER BY id DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Content
	for rows.Next() {
		var c Content
		if e = rows.Scan(&c.ID, &c.PublicID, &c.Kind, &c.Current, &c.Published); e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) Revision(id int64) (Revision, error) {
	var r Revision
	e := s.DB.QueryRow("SELECT r.id,r.content_id,c.public_id,c.kind,r.title,r.slug,r.body,r.summary,r.language,r.date,r.created,coalesce(c.current_revision,0),coalesce(c.published_revision,0) FROM revisions r JOIN content c ON c.id=r.content_id WHERE r.id=?", id).Scan(&r.ID, &r.ContentID, &r.PublicID, &r.Kind, &r.Title, &r.Slug, &r.Body, &r.Summary, &r.Language, &r.Date, &r.Created, &r.Current, &r.Published)
	if e != nil {
		return r, e
	}
	rows, e := s.DB.Query("SELECT c.id,c.slug,c.name,coalesce(c.published_name,'') FROM categories c JOIN revision_categories rc ON rc.category_id=c.id WHERE rc.revision_id=? ORDER BY c.slug", id)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	for rows.Next() {
		var c Category
		if e = rows.Scan(&c.ID, &c.Slug, &c.Name, &c.PublishedName); e != nil {
			return r, e
		}
		r.Categories = append(r.Categories, c)
	}
	return r, rows.Err()
}
func (s *Store) History(id int64) ([]int64, error) {
	rows, e := s.DB.Query("SELECT id FROM revisions WHERE content_id=? ORDER BY id DESC", id)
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

type Source struct{ Source, Kind, ID, Digest string }

func (s *Store) Save(id int64, in Input, publicID int64) (int64, int64, error) {
	return s.save(id, in, publicID, nil, "")
}
func (s *Store) ImportSave(id int64, in Input, publicID int64, src Source) (int64, int64, error) {
	return s.save(id, in, publicID, &src, "")
}

// Creation returns the first committed revision for a retried creation request.
func (s *Store) Creation(key string) (int64, int64, error) {
	var id, rev int64
	err := s.DB.QueryRow("SELECT content_id,revision_id FROM create_requests WHERE key=?", key).Scan(&id, &rev)
	return id, rev, err
}

func (s *Store) Create(key string, in Input) (int64, int64, error) {
	return s.save(0, in, 0, nil, key)
}

func (s *Store) save(id int64, in Input, publicID int64, source *Source, key string) (int64, int64, error) {
	autoSlug := in.AutoSlug || (id == 0 && in.Slug == "")
	if autoSlug {
		in.Slug = GenerateSlug(in.Title, in.Kind)
	}
	if e := in.Validate(); e != nil {
		return 0, 0, e
	}
	if d, e := time.Parse(time.RFC3339, in.Date); e == nil {
		in.Date = d.UTC().Format(time.RFC3339)
	}
	tx, e := s.DB.Begin()
	if e != nil {
		return 0, 0, e
	}
	defer tx.Rollback()
	if key != "" {
		var existing, rev int64
		err := tx.QueryRow("SELECT content_id,revision_id FROM create_requests WHERE key=?", key).Scan(&existing, &rev)
		if err == nil {
			return existing, rev, tx.Commit()
		}
		if !IsMissing(err) {
			return 0, 0, err
		}
	}
	if autoSlug && id != 0 {
		var publishedSlug string
		e = tx.QueryRow(`SELECT coalesce((SELECT r.slug FROM content c
			JOIN revisions r ON r.id=c.published_revision WHERE c.id=?), '')`, id).Scan(&publishedSlug)
		if e != nil {
			return 0, 0, e
		}
		if publishedSlug != "" {
			in.Slug = publishedSlug
			autoSlug = false
		}
	}
	if autoSlug {
		base := in.Slug
		for suffix := 2; ; suffix++ {
			var exists bool
			e = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM content c JOIN revisions r
				ON r.id=c.current_revision OR r.id=c.published_revision
				WHERE c.kind=? AND c.id<>? AND c.deleted_at IS NULL AND r.slug=?)`, in.Kind, id, in.Slug).Scan(&exists)
			if e != nil {
				return 0, 0, e
			}
			if !exists {
				break
			}
			if suffix > 10000 {
				return 0, 0, fmt.Errorf("could not generate a unique slug")
			}
			in.Slug = fmt.Sprintf("%s-%d", base, suffix)
		}
	}
	if id == 0 {
		if publicID == 0 {
			if e = tx.QueryRow("SELECT coalesce(max(public_id),0)+1 FROM content").Scan(&publicID); e != nil {
				return 0, 0, e
			}
		}
		res, err := tx.Exec("INSERT INTO content(public_id,kind) VALUES(?,?)", publicID, in.Kind)
		if err != nil {
			return 0, 0, err
		}
		id, e = res.LastInsertId()
		if e != nil {
			return 0, 0, e
		}
	} else {
		var current, published int64
		var kind string
		if e = tx.QueryRow("SELECT coalesce(current_revision,0),coalesce(published_revision,0),kind FROM content WHERE id=? AND deleted_at IS NULL", id).Scan(&current, &published, &kind); e != nil {
			return 0, 0, e
		}
		if current != in.Baseline {
			return 0, 0, ErrConflict
		}
		if kind != in.Kind {
			return 0, 0, fmt.Errorf("cannot change content type")
		}
		if kind == "page" && published != 0 {
			var slug string
			if e = tx.QueryRow("SELECT slug FROM revisions WHERE id=?", published).Scan(&slug); e != nil {
				return 0, 0, e
			}
			if slug != in.Slug {
				return 0, 0, fmt.Errorf("published page slug cannot be changed")
			}
		}
		var title, slug, body, summary, lang, date string
		if e = tx.QueryRow("SELECT title,slug,body,summary,language,date FROM revisions WHERE id=?", current).Scan(&title, &slug, &body, &summary, &lang, &date); e != nil {
			return 0, 0, e
		}
		if !in.ForceRevision && title == in.Title && slug == in.Slug && body == in.Body && summary == in.Summary && lang == in.Language && date == in.Date {
			rows, err := tx.Query("SELECT category_id FROM revision_categories WHERE revision_id=? ORDER BY category_id", current)
			if err != nil {
				return 0, 0, err
			}
			var old []int64
			for rows.Next() {
				var n int64
				if err = rows.Scan(&n); err != nil {
					rows.Close()
					return 0, 0, err
				}
				old = append(old, n)
			}
			rows.Close()
			cats := append([]int64(nil), in.Categories...)
			sort.Slice(cats, func(i, j int) bool { return cats[i] < cats[j] })
			if fmt.Sprint(old) == fmt.Sprint(cats) {
				if source != nil {
					if e = mapSource(tx, *source, id, current); e != nil {
						return 0, 0, e
					}
				}
				return id, current, tx.Commit()
			}
		}
	}
	res, e := tx.Exec("INSERT INTO revisions(content_id,title,slug,body,summary,language,date,created) VALUES(?,?,?,?,?,?,?,?)", id, in.Title, in.Slug, in.Body, in.Summary, in.Language, in.Date, Now())
	if e != nil {
		return 0, 0, e
	}
	rev, e := res.LastInsertId()
	if e != nil {
		return 0, 0, e
	}
	for _, cat := range in.Categories {
		if _, e = tx.Exec("INSERT INTO revision_categories VALUES(?,?)", rev, cat); e != nil {
			return 0, 0, e
		}
	}
	seen := map[string]bool{}
	for _, m := range mediaPattern.FindAllStringSubmatch(in.Body, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		if _, e = tx.Exec("INSERT INTO revision_media VALUES(?,?)", rev, m[1]); e != nil {
			return 0, 0, fmt.Errorf("unknown media reference: %w", e)
		}
	}
	if _, e = tx.Exec("UPDATE content SET current_revision=? WHERE id=?", rev, id); e != nil {
		return 0, 0, e
	}
	if source != nil {
		if e = mapSource(tx, *source, id, rev); e != nil {
			return 0, 0, e
		}
	}
	if key != "" {
		if _, e = tx.Exec("INSERT INTO create_requests(key,content_id,revision_id) VALUES(?,?,?)", key, id, rev); e != nil {
			return 0, 0, e
		}
	}
	return id, rev, tx.Commit()
}
func (s *Store) Trash(id int64) error {
	res, e := s.DB.Exec("UPDATE content SET deleted_at=? WHERE id=? AND published_revision IS NULL AND deleted_at IS NULL", Now(), id)
	if e != nil {
		return e
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return fmt.Errorf("content must be withdrawn before deletion")
	}
	return nil
}
func (s *Store) Categories() ([]Category, error) {
	rows, e := s.DB.Query("SELECT id,slug,name,coalesce(published_name,'') FROM categories ORDER BY slug")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if e = rows.Scan(&c.ID, &c.Slug, &c.Name, &c.PublishedName); e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) SaveCategory(id int64, slug, name string) error {
	if !ValidSlug(slug) || strings.TrimSpace(name) == "" || len(name) > 200 {
		return fmt.Errorf("invalid category")
	}
	if id == 0 {
		// SQLite may reuse a deleted rowid. A retained release can still
		// refer to that ID when its published names are restored.
		_, e := s.DB.Exec(`INSERT INTO categories(id,slug,name)
 SELECT 1 + max(coalesce((SELECT max(id) FROM categories),0),
                coalesce((SELECT max(CAST(j.key AS INTEGER)) FROM releases r,
                          json_each(r.manifest,'$.categories') j),0)), ?, ?`, slug, name)
		return e
	}
	_, e := s.DB.Exec("UPDATE categories SET name=? WHERE id=? AND slug=?", name, id, slug)
	return e
}
func (s *Store) DeleteCategory(id int64) error {
	_, e := s.DB.Exec("DELETE FROM categories WHERE id=? AND NOT EXISTS(SELECT 1 FROM revision_categories WHERE category_id=?)", id, id)
	if e != nil {
		return e
	}
	var n int
	if e = s.DB.QueryRow("SELECT count(*) FROM categories WHERE id=?", id).Scan(&n); e != nil {
		return e
	}
	if n != 0 {
		return fmt.Errorf("category is referenced by a revision")
	}
	return nil
}
func (s *Store) Published() (map[int64]int64, error) {
	rows, e := s.DB.Query("SELECT id,published_revision FROM content WHERE published_revision IS NOT NULL AND deleted_at IS NULL ORDER BY id")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id, rev int64
		if e = rows.Scan(&id, &rev); e != nil {
			return nil, e
		}
		out[id] = rev
	}
	return out, rows.Err()
}
func (s *Store) ApplyManifest(id, manifest string, pointers map[int64]int64, site Site, categories map[int64]string) error {
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE content SET published_revision=NULL"); e != nil {
		return e
	}
	for cid, rid := range pointers {
		res, err := tx.Exec("UPDATE content SET published_revision=?,deleted_at=NULL WHERE id=? AND EXISTS(SELECT 1 FROM revisions WHERE id=? AND content_id=?)", rid, cid, rid, cid)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n != 1 {
			return fmt.Errorf("invalid manifest revision")
		}
	}
	if _, e = tx.Exec("UPDATE categories SET published_name=NULL"); e != nil {
		return e
	}
	for cid, name := range categories {
		if _, e = tx.Exec("UPDATE categories SET published_name=? WHERE id=?", name, cid); e != nil {
			return e
		}
	}
	raw, e := json.Marshal(site)
	if e != nil {
		return e
	}
	b := string(raw)
	if _, e = tx.Exec("UPDATE settings SET published=? WHERE id=1", b); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE releases SET status='previous' WHERE status='active'"); e != nil {
		return e
	}
	if _, e = tx.Exec("UPDATE releases SET status='active' WHERE id=?", id); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) RecordRelease(id, status, manifest string) error {
	_, e := s.DB.Exec("INSERT INTO releases(id,status,created,manifest) VALUES(?,?,?,?)", id, status, Now(), manifest)
	return e
}
func (s *Store) Releases() ([]string, error) {
	rows, e := s.DB.Query("SELECT id||' '||status||' '||created FROM releases ORDER BY created DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if e = rows.Scan(&v); e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
