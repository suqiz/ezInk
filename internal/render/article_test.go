package render

import (
	"strings"
	"testing"

	"ezink/internal/store"
)

func TestArticleOutline(t *testing.T) {
	body := `<h2>Wind &amp; <strong>water</strong></h2><h3>风与水</h3><h2>Wind &amp; water</h2><blockquote><h2>Quoted</h2></blockquote><h2>Wind &amp; water-2</h2>`
	p := MakePost(store.Site{Language: "zh-CN", Timezone: "Asia/Shanghai"}, store.Revision{Kind: "post", Date: "2025-12-31T18:00:00Z", Title: "Notes", Summary: "<em>Manual</em>"}, body)
	if p.Year != "2026" || p.Language != "zh-CN" || p.Excerpt != "<em>Manual</em>" || len(p.Headings) != 4 {
		t.Fatal(p)
	}
	for i, id := range []string{"wind-water", "风与水", "wind-water-2", "wind-water-2-2"} {
		if p.Headings[i].ID != id || !strings.Contains(string(p.HTML), `id="`+id+`"`) {
			t.Fatal(p)
		}
	}
}

func BenchmarkRepeatedHeadings(b *testing.B) {
	body := strings.Repeat("<h2>Notes</h2>", 2000)
	b.ReportAllocs()
	for b.Loop() {
		_, headings, _ := sections(body)
		if len(headings) != 2000 || headings[1999].ID != "notes-2000" {
			b.Fatal("incorrect duplicate heading IDs")
		}
	}
}

func TestExcerptProse(t *testing.T) {
	prose := `<pre>secret</pre><table><tr><td>data</td></tr></table><p>A day at the harbour.</p><img alt="hidden">`
	if got := Excerpt(prose); got != "A day at the harbour." {
		t.Fatal(got)
	}
	if got := Excerpt("<p>" + strings.Repeat("winter ", 30) + "extraordinary</p>"); !strings.HasSuffix(got, "winter…") {
		t.Fatal(got)
	}
}
