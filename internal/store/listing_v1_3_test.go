package store_test

import (
	"path/filepath"
	"reflect"
	"testing"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/store"
)

func TestListingFiltersPublishedAndDraftContent(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if err := instance.Init(dir, config.Default(), "writer", auth.Token()); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	save := func(kind, title string, id, baseline int64) (int64, int64) {
		t.Helper()
		cid, rid, err := s.Save(id, store.Input{Kind: kind, Title: title, Body: "A field note.",
			Language: "en", Date: "2026-01-01T10:00:00Z", Baseline: baseline, AutoSlug: true}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return cid, rid
	}
	published, _ := save("post", "Published", 0, 0)
	modified, rev := save("post", "Modified", 0, 0)
	draft, _ := save("post", "Draft 100%", 0, 0)
	page, _ := save("page", "About", 0, 0)
	if _, err = s.DB.Exec("UPDATE content SET published_revision=current_revision WHERE id IN (?,?)", published, modified); err != nil {
		t.Fatal(err)
	}
	save("post", "Modified again", modified, rev)
	check := func(f store.Filter, expected ...int64) {
		t.Helper()
		f.Limit = 20
		items, err := s.ListContent(f)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]int64, 0, len(items))
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		if !reflect.DeepEqual(ids, expected) {
			t.Fatalf("%+v got %v, want %v", f, ids, expected)
		}
	}
	check(store.Filter{Kind: "post", Status: "Published"}, published)
	check(store.Filter{Kind: "post", Status: "Modified"}, modified)
	check(store.Filter{Kind: "post", Status: "Draft"}, draft)
	check(store.Filter{Kind: "post", Status: "writing"}, modified, draft)
	check(store.Filter{Kind: "all", Search: "100%"}, draft)
	check(store.Filter{Kind: "page"}, page)
	if err = s.Trash(draft); err != nil {
		t.Fatal(err)
	}
	check(store.Filter{Kind: "post", Status: "Draft", Trash: true}, draft)
}
