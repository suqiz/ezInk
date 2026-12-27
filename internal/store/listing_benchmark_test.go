package store_test

import (
	"fmt"
	"path/filepath"
	"testing"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/instance"
	"ezink/internal/store"
)

func BenchmarkDashboardStore(b *testing.B) {
	for _, n := range []int{100, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), "site")
			if err := instance.Init(dir, config.Default(), "benchmark", auth.Token()); err != nil {
				b.Fatal(err)
			}
			s, err := store.Open(dir)
			if err != nil {
				b.Fatal(err)
			}
			defer s.Close()
			for i := 1; i <= n; i++ {
				_, _, err = s.Save(0, store.Input{Kind: "post", Title: fmt.Sprintf("Field notes %d", i), Body: "A short observation beside the river.", Date: "2026-01-01T10:00:00Z"}, 0)
				if err != nil {
					b.Fatal(err)
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err = s.ListContent(store.Filter{Kind: "post", Status: "writing", Limit: 3}); err != nil {
					b.Fatal(err)
				}
				if _, err = s.ListContent(store.Filter{Kind: "post", Limit: 21}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDashboardPublishedStore(b *testing.B) {
	dir := filepath.Join(b.TempDir(), "site")
	if err := instance.Init(dir, config.Default(), "benchmark", auth.Token()); err != nil {
		b.Fatal(err)
	}
	s, err := store.Open(dir)
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	for i := 1; i <= 1000; i++ {
		if _, _, err = s.Save(0, store.Input{Kind: "post", Title: fmt.Sprintf("Field notes %d", i), Body: "A short observation beside the river.", Date: "2026-01-01T10:00:00Z"}, 0); err != nil {
			b.Fatal(err)
		}
	}
	if _, err = s.DB.Exec("UPDATE content SET published_revision=current_revision"); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err = s.ListContent(store.Filter{Kind: "post", Status: "writing", Limit: 3}); err != nil {
			b.Fatal(err)
		}
		if _, err = s.ListContent(store.Filter{Kind: "post", Limit: 21}); err != nil {
			b.Fatal(err)
		}
	}
}
