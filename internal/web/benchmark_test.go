package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/publish"
	"ezink/internal/store"
	"ezink/internal/web"
)

func BenchmarkRoutes(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), "site")
			cfg := config.Default()
			if err := instance.Init(dir, cfg, "writer", testPassword); err != nil {
				b.Fatal(err)
			}
			s, err := store.Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			p := &publish.Publisher{Store: s, Dir: dir, BaseURL: cfg.BaseURL}
			change := publish.Change{Revisions: map[int64]int64{}}
			for i := 1; i <= n; i++ {
				id, rev, err := s.Save(0, store.Input{Kind: "post", Title: fmt.Sprintf("Field notes %d", i), Body: "How long does it take to travel from the river to the island?", Date: "2026-01-01T10:00:00Z"}, 0)
				if err != nil {
					b.Fatal(err)
				}
				change.Revisions[id] = rev
			}
			if _, err := p.Build(change); err != nil {
				b.Fatal(err)
			}
			a, err := web.New(s, p, cfg)
			if err != nil {
				b.Fatal(err)
			}
			token := auth.Token()
			if err = s.SessionPut(auth.Digest(token), auth.Token(), "2099-01-01T00:00:00Z"); err != nil {
				b.Fatal(err)
			}
			h := a.Handler()
			if _, _, err := p.Current(); err != nil {
				b.Fatal(err)
			}
			b.Run("Manifest", func(b *testing.B) {
				for i := 0; i < b.N; i++ {
					if _, _, err := p.Current(); err != nil {
						b.Fatal(err)
					}
				}
			})
			for _, path := range []string{"/", "/archives/1", "/admin/"} {
				b.Run(path, func(b *testing.B) {
					req := httptest.NewRequest("GET", cfg.BaseURL+path, nil)
					req.AddCookie(&http.Cookie{Name: "ezink_session", Value: token})
					for i := 0; i < b.N; i++ {
						w := httptest.NewRecorder()
						h.ServeHTTP(w, req)
						if w.Code != 200 {
							b.Fatal(w.Code)
						}
					}
				})
			}
		})
	}
}
