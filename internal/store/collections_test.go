package store_test

import (
	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/store"
	"fmt"
	"path/filepath"
	"testing"
)

func TestMediaCollections(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if e := instance.Init(dir, config.Default(), "writer", auth.Token()); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	ids := []string{}
	for i := 1; i <= 3; i++ {
		id, d := fmt.Sprintf("%032x", i), fmt.Sprintf("%064x", i)
		m := store.Media{ID: id, Original: "image.png", Storage: id + "-" + d + ".png", Digest: d, MIME: "image/png", Width: 1, Height: 1}
		if e = s.AddMedia(m); e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
	}
	a, e := s.SaveCollection(0, "  Tokyo  ")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCollection(0, "tokyo"); e == nil {
		t.Fatal("duplicate name")
	}
	b, e := s.SaveCollection(0, "会议")
	if e != nil {
		t.Fatal(e)
	}
	if e = s.SetMediaCollections(ids[0], []int64{a, b}); e != nil {
		t.Fatal(e)
	}
	if e = s.ChangeCollectionMembers(a, []string{ids[1], "bad"}, true); e == nil {
		t.Fatal("invalid batch accepted")
	}
	if e = s.ChangeCollectionMembers(a, []string{ids[1], ids[1]}, true); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCollection(a, "Renamed"); e != nil {
		t.Fatal(e)
	}
	r, e := s.QueryMedia(store.MediaFilter{Collection: fmt.Sprint(a), Limit: 20})
	if e != nil || r.All != 2 {
		t.Fatal(r, e)
	}
	r, e = s.QueryMedia(store.MediaFilter{Collection: "uncategorized", Limit: 20})
	if e != nil || r.All != 1 || r.Images[0].ID != ids[2] {
		t.Fatal(r, e)
	}
	if e = s.DeleteCollection(a); e != nil {
		t.Fatal(e)
	}
	r, e = s.QueryMedia(store.MediaFilter{Collection: "uncategorized", Limit: 20})
	if e != nil || r.All != 2 {
		t.Fatal(r, e)
	}
	if e = s.DeleteMedia(ids[0]); e != nil {
		t.Fatal(e)
	}
	list, e := s.Collections()
	if e != nil || len(list) != 1 || list[0].Count != 0 {
		t.Fatal(list, e)
	}
}
