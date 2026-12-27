package store_test

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/store"
)

func TestMediaScaleQueries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "site")
	if e := instance.Init(dir, config.Default(), "writer", auth.Token()); e != nil {
		t.Fatal(e)
	}
	s, e := store.Open(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	tx, e := s.DB.Begin()
	if e != nil {
		t.Fatal(e)
	}
	for i := 1; i <= 1000; i++ {
		id, d := fmt.Sprintf("%032x", i), fmt.Sprintf("%064x", i)
		if _, e = tx.Exec("INSERT INTO media VALUES(?,?,?,?,?,?,?,?)", id, fmt.Sprintf("IMG_%d.png", i), id+"-"+d+".png", "image/png", 8, 8, d, 1); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec("INSERT INTO media_uploads VALUES(?,?)", id, "2025-01-31T16:00:00.123456789Z"); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec("INSERT INTO media_library VALUES(?,?,?,?)", id, "", "", int64(i%10+100)); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec("INSERT INTO content(id,public_id,kind,current_revision) VALUES(?,?,?,?)", i, i, "post", 2*i); e != nil {
			t.Fatal(e)
		}
		for j := 0; j < 2; j++ {
			title := "Field notes"
			if i%10 == 0 {
				title = "Tokyo Conference"
			}
			if _, e = tx.Exec("INSERT INTO revisions VALUES(?,?,?,?,?,?,?,?,?)", 2*i-1+j, i, title, "field", "", "", "en", "2025-01-01T00:00:00Z", "2025-01-01T00:00:00Z"); e != nil {
				t.Fatal(e)
			}
			if _, e = tx.Exec("INSERT INTO revision_media VALUES(?,?)", 2*i-1+j, id); e != nil {
				t.Fatal(e)
			}
		}
	}
	if e = tx.Commit(); e != nil {
		t.Fatal(e)
	}
	if _, e = s.SaveCollection(0, "Tokyo"); e != nil {
		t.Fatal(e)
	}
	if _, e = s.DB.Exec("INSERT INTO collection_media SELECT 1,id FROM media WHERE cast(substr(original,5,instr(original,'.')-5) AS INTEGER)%10=0"); e != nil {
		t.Fatal(e)
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	cases := []struct {
		name   string
		filter store.MediaFilter
		want   int
	}{
		{"list", store.MediaFilter{Limit: 20}, 1000},
		{"title", store.MediaFilter{Search: "Tokyo Conference", Limit: 20}, 100},
		{"combined", store.MediaFilter{Search: "Tokyo Conference", Month: "2025-02", Type: "png", Usage: "in-use", Collection: "1", Location: loc, Limit: 20}, 100},
		{"size", store.MediaFilter{Sort: "largest", Limit: 20}, 1000},
	}
	t.Logf("environment %s/%s %s; 1000 media, 2000 revisions and references; 10 runs per query", runtime.GOOS, runtime.GOARCH, runtime.Version())
	for _, c := range cases {
		start := time.Now()
		for i := 0; i < 10; i++ {
			r, e := s.QueryMedia(c.filter)
			if e != nil || r.All != c.want || len(r.Images) != 20 {
				t.Fatalf("%s: %v %+v", c.name, e, r)
			}
		}
		t.Logf("%s mean %.3f ms", c.name, float64(time.Since(start).Microseconds())/10000)
	}
	for _, q := range []string{
		"SELECT 1 FROM revision_media WHERE media_id='x'",
		"SELECT 1 FROM source_media WHERE media_id='x'",
		"SELECT id FROM media WHERE digest='x' AND original_available=1 ORDER BY id",
		"SELECT media_id FROM collection_media WHERE collection_id=1",
		"SELECT media_id FROM media_library ORDER BY source_bytes DESC",
	} {
		rows, e := s.DB.Query("EXPLAIN QUERY PLAN " + q)
		if e != nil {
			t.Fatal(e)
		}
		var details []string
		for rows.Next() {
			var a, b, c int
			var d string
			if e = rows.Scan(&a, &b, &c, &d); e != nil {
				t.Fatal(e)
			}
			details = append(details, d)
		}
		rows.Close()
		t.Logf("%s: %s", q, strings.Join(details, " | "))
	}
}
