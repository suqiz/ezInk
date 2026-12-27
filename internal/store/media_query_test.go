package store_test

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/store"
)

func TestMediaQueryHistoryAndFilters(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if err := instance.Init(dir, config.Default(), "writer", auth.Token()); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ids := make([]string, 45)
	for i := range ids {
		ids[i] = fmt.Sprintf("%032x", i+1)
		digest := fmt.Sprintf("%064x", i+1)
		m := store.Media{ID: ids[i], Original: fmt.Sprintf("IMG_%d.png", i), Storage: ids[i] + "-" + digest + ".png", MIME: "image/png", Digest: digest, Width: 8, Height: 8, OriginalAvailable: true}
		if err = s.AddMedia(m); err != nil {
			t.Fatal(err)
		}
		if _, err = s.DB.Exec("UPDATE media_uploads SET created=? WHERE id=?", "2025-01-31T16:00:00.123456789Z", ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.DB.Exec("DELETE FROM media_uploads WHERE id=?", ids[44]); err != nil {
		t.Fatal(err)
	}
	save := func(kind, title, body string, id, baseline int64) (int64, int64) {
		t.Helper()
		c, r, e := s.Save(id, store.Input{Kind: kind, Title: title, Body: body, Language: "en", Date: "2025-01-01T00:00:00Z", Baseline: baseline, AutoSlug: true}, 0)
		if e != nil {
			t.Fatal(e)
		}
		return c, r
	}
	c, r := save("post", "Tokyo Conference", "![a](media:"+ids[0]+")", 0, 0)
	save("post", "New title", "![b](media:"+ids[1]+")", c, r)
	save("page", "Tokyo Conference", "![c](media:"+ids[0]+")", 0, 0)
	trash, _ := save("post", "Tokyo Conference", "![d](media:"+ids[2]+")", 0, 0)
	if err = s.Trash(trash); err != nil {
		t.Fatal(err)
	}
	if err = s.MapSourceMedia("test", "1", "digest", ids[3]); err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	query := func(f store.MediaFilter) store.MediaResult {
		t.Helper()
		f.Location = loc
		result, e := s.QueryMedia(f)
		if e != nil {
			t.Fatal(e)
		}
		return result
	}
	a := query(store.MediaFilter{Search: "  tokyo conference  ", Limit: 20})
	if a.All != 2 || a.InUse != 2 || a.Unused != 0 || len(a.Images) != 2 {
		t.Fatalf("title history: %+v", a)
	}
	b := query(store.MediaFilter{Search: "new title", Limit: 20})
	if b.All != 2 {
		t.Fatalf("current title must include all revisions: %+v", b)
	}
	c1 := query(store.MediaFilter{Month: "2025-02", Type: "png", Usage: "unused", Sort: "largest", Limit: 20})
	if c1.All != 44 || c1.InUse != 4 || c1.Unused != 40 || len(c1.Images) != 20 {
		t.Fatalf("facets: %+v", c1)
	}
	seen := map[string]bool{}
	for offset := 0; offset < 45; offset += 20 {
		result := query(store.MediaFilter{Offset: offset, Limit: 20, Sort: "largest"})
		for _, m := range result.Images {
			if seen[m.ID] {
				t.Fatal("duplicate page entry")
			}
			seen[m.ID] = true
		}
	}
	if len(seen) != 45 {
		t.Fatal(len(seen))
	}
	last := query(store.MediaFilter{Sort: "oldest", Offset: 44, Limit: 1})
	if len(last.Images) != 1 || last.Images[0].ID != ids[44] {
		t.Fatalf("unknown date must be last: %+v", last)
	}
	if q := query(store.MediaFilter{Search: "%_ \" &", Limit: 20}); q.All != 0 {
		t.Fatal(q.All)
	}
}
