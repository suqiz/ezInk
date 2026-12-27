package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ezink/internal/assets"
	_ "modernc.org/sqlite"
)

type Store struct {
	DB  *sql.DB
	Dir string
}
type Site struct {
	Logo             []byte `json:"logo,omitempty"`
	Icon             []byte `json:"icon,omitempty"`
	Language         string `json:"language,omitempty"`
	Title            string `json:"title"`
	Subtitle         string `json:"subtitle"`
	Author           string `json:"author"`
	Timezone         string `json:"timezone"`
	License          string `json:"license"`
	Theme            string `json:"theme"`
	Navigation       []Nav  `json:"navigation"`
	HomePostsPerPage int    `json:"home_posts_per_page,omitempty"`
	FeedLimit        int    `json:"feed_limit,omitempty"`
	FeedMode         string `json:"feed_mode,omitempty"`
}
type Nav struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

const DefaultHomePostsPerPage = 10

// Releases created before 1.5.1 have no homepage page size.
func (s Site) HomePageSize() int {
	if s.HomePostsPerPage <= 0 {
		return DefaultHomePostsPerPage
	}
	return s.HomePostsPerPage
}

func DefaultSite() Site {
	return Site{Language: "en", Title: "My site", Timezone: "Asia/Shanghai", Theme: "default", License: "CC BY-NC-SA 4.0", HomePostsPerPage: DefaultHomePostsPerPage, FeedLimit: 20, FeedMode: "full"}
}
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func Open(dir string) (*Store, error) {
	if err := rollbackRestore(dir); err != nil {
		return nil, err
	}
	return openDatabase(dir)
}

func openDatabase(dir string) (*Store, error) {
	path, err := filepath.Abs(filepath.Join(dir, "private", "ezink.db"))
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("database must be a regular file")
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "busy_timeout(5000)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	s := &Store{db, dir}
	if err = s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}
func (s *Store) Close() error { return s.DB.Close() }
func (s *Store) migrate() error {
	var v int
	if err := s.DB.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	files, err := assets.Files.ReadDir("migrations")
	if err != nil {
		return err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	if v > len(files) {
		return fmt.Errorf("database version %d is newer than supported %d", v, len(files))
	}
	if v > 0 && v < len(files) {
		backup := filepath.Join(s.Dir, "backups", "pre-migration-"+time.Now().UTC().Format("20060102T150405.000000000")+".db")
		if err := os.MkdirAll(filepath.Dir(backup), 0700); err != nil {
			return err
		}
		if _, err := s.DB.Exec("VACUUM INTO ?", backup); err != nil {
			return fmt.Errorf("pre-migration backup: %w", err)
		}
		if err := os.Chmod(backup, 0600); err != nil {
			return err
		}
	}
	for i := v; i < len(files); i++ {
		b, err := assets.Files.ReadFile("migrations/" + files[i].Name())
		if err != nil {
			return err
		}
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(string(b)); err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", i+1))
		}
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) Initialize(username, hash string) error {
	b, _ := json.Marshal(DefaultSite())
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("INSERT INTO users(id,username,password_hash) VALUES(1,?,?)", username, hash); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO settings(id,draft,published) VALUES(1,?,?)", string(b), string(b)); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) Site(published bool) (Site, error) {
	var site Site
	var b string
	col := "draft"
	if published {
		col = "published"
	}
	err := s.DB.QueryRow("SELECT " + col + " FROM settings WHERE id=1").Scan(&b)
	if err != nil {
		return site, err
	}
	err = json.Unmarshal([]byte(b), &site)
	return site, err
}
func (s *Store) SaveSite(site Site) error {
	b, e := json.Marshal(site)
	if e != nil {
		return e
	}
	_, e = s.DB.Exec("UPDATE settings SET draft=? WHERE id=1", string(b))
	return e
}
func (s *Store) User() (string, string, error) {
	var u, h string
	e := s.DB.QueryRow("SELECT username,password_hash FROM users WHERE id=1").Scan(&u, &h)
	return u, h, e
}

// UpdateUser changes the credentials and revokes all existing sessions together.
func (s *Store) UpdateUser(username, hash, previousHash string) error {
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	res, e := tx.Exec("UPDATE users SET username=?,password_hash=? WHERE id=1 AND password_hash=?", username, hash, previousHash)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return ErrConflict
	}
	if _, e = tx.Exec("DELETE FROM sessions"); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) SessionPut(hash, csrf, expires string) error {
	tx, e := s.DB.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("DELETE FROM sessions WHERE expires <= ?", Now()); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO sessions VALUES(?,?,?)", hash, csrf, expires); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) SessionGet(hash string) (string, error) {
	var csrf, expires string
	e := s.DB.QueryRow("SELECT csrf,expires FROM sessions WHERE token_hash=?", hash).Scan(&csrf, &expires)
	if e != nil {
		return "", e
	}
	t, e := time.Parse(time.RFC3339Nano, expires)
	if e != nil || !time.Now().Before(t) {
		return "", sql.ErrNoRows
	}
	return csrf, nil
}
func (s *Store) SessionDelete(hash string) error {
	_, e := s.DB.Exec("DELETE FROM sessions WHERE token_hash=?", hash)
	return e
}

var ErrConflict = errors.New("content changed in another editor")
var ErrNotFound = errors.New("not found")

func IsMissing(e error) bool    { return errors.Is(e, sql.ErrNoRows) || errors.Is(e, ErrNotFound) }
func (s *Store) String() string { return strings.TrimSuffix(s.Dir, "/") }

// OpenReadOnly never runs migrations or creates a database.
func OpenReadOnly(dir string) (*Store, error) {
	path, e := filepath.Abs(filepath.Join(dir, "private", "ezink.db"))
	if e != nil {
		return nil, e
	}
	if _, e = os.Stat(path); e != nil {
		return nil, e
	}
	u := url.URL{Scheme: "file", Path: path}
	q := u.Query()
	q.Set("mode", "ro")
	q.Add("_pragma", "foreign_keys(1)")
	u.RawQuery = q.Encode()
	db, e := sql.Open("sqlite", u.String())
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	var version int
	if e = db.QueryRow("PRAGMA user_version").Scan(&version); e != nil {
		db.Close()
		return nil, e
	}
	files, e := assets.Files.ReadDir("migrations")
	if e != nil || version != len(files) {
		db.Close()
		return nil, fmt.Errorf("database version cannot be inspected read-only")
	}
	return &Store{DB: db, Dir: dir}, nil
}
