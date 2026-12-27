package render

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExcerpt(t *testing.T) {
	got := Excerpt(`<p><img src="/media/a.png" alt="hidden">开头 &amp; <strong>正文</strong></p><p>第二段</p>`)
	if got != "开头 & 正文 第二段" {
		t.Fatalf("unexpected excerpt %q", got)
	}
	got = Excerpt("<p>" + strings.Repeat("中文", 100) + "</p>")
	if !strings.HasSuffix(got, "…") || utf8.RuneCountInString(got) != excerptLength+1 {
		t.Fatalf("unexpected truncation %q", got)
	}
	if got = Excerpt(`<p><img src="/media/a.png" alt="hidden"></p>`); got != "" {
		t.Fatalf("image produced text %q", got)
	}
}
