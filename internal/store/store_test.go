package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNotFoundPageSlug(t *testing.T) {
	in := Input{Kind: "page", Title: "404", Slug: "404", Date: Now()}
	if err := in.Validate(); err == nil {
		t.Fatal("page would overwrite the 404.html error document")
	}
	in.Slug = GenerateSlug(in.Title, in.Kind)
	if in.Slug != "404-page" || in.Validate() != nil {
		t.Fatal(in)
	}
}

func TestMigrationBackupAndFutureVersion(t *testing.T) {
	dir := t.TempDir()
	if e := os.MkdirAll(filepath.Join(dir, "private"), 0700); e != nil {
		t.Fatal(e)
	}
	db := filepath.Join(dir, "private", "ezink.db")
	if e := os.WriteFile(db, nil, 0600); e != nil {
		t.Fatal(e)
	}
	s, e := Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("DROP TABLE collection_media; DROP TABLE collections; DROP TABLE media_library; DROP INDEX media_digest_available; DROP INDEX media_uploads_created; DROP TABLE create_requests; DROP TABLE media_variants; ALTER TABLE media DROP COLUMN original_available; DROP TABLE source_media; PRAGMA user_version=1"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	s, e = Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	files, e := os.ReadDir(filepath.Join(dir, "backups"))
	if e != nil || len(files) != 1 {
		t.Fatal(files, e)
	}
	if _, e = s.DB.Exec("PRAGMA user_version=999"); e != nil {
		t.Fatal(e)
	}
	s.Close()
	if _, e = Open(dir); e == nil {
		t.Fatal("accepted future schema")
	}
}
func TestMissingDatabaseIsNotCreated(t *testing.T) {
	dir := t.TempDir()
	if _, e := Open(dir); e == nil {
		t.Fatal("opened missing database")
	}
	if _, e := os.Stat(filepath.Join(dir, "private", "ezink.db")); !os.IsNotExist(e) {
		t.Fatal("created database")
	}
}
