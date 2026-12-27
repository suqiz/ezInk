package render_test

import (
	"ezink/internal/render"
	"golang.org/x/net/html"
	"strings"
	"testing"
)

func TestResponsiveAltText(t *testing.T) {
	for _, tc := range []struct{ markdown, alt string }{
		{"街角（北京） · A & B", "街角（北京） · A & B"},
		{"山野笔记，清晨。", "山野笔记，清晨。"},
		{"A & B", "A & B"},
		{`A "quote" \[brackets\] \\ 中文`, `A "quote" [brackets] \ 中文`},
	} {
		t.Run(tc.alt, func(t *testing.T) {
			out, e := render.MarkdownResponsive("!["+tc.markdown+"](media:sample)", func(string) (render.Image, error) {
				return render.Image{URL: "/media/test.png", Width: 10, Height: 10}, nil
			})
			if e != nil {
				t.Fatal(e)
			}
			z := html.NewTokenizer(strings.NewReader(out))
			found := false
			for {
				tt := z.Next()
				if tt == html.ErrorToken {
					break
				}
				if tt == html.StartTagToken || tt == html.SelfClosingTagToken {
					tok := z.Token()
					if tok.Data == "img" {
						found = true
						for _, a := range tok.Attr {
							if a.Key == "alt" && a.Val != tc.alt {
								t.Errorf("alt = %q, want %q; HTML %s", a.Val, tc.alt, out)
							}
						}
					}
				}
			}
			if !found {
				t.Fatal("no image")
			}
		})
	}
}
