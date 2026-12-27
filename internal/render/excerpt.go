package render

import (
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

const excerptLength = 160

// Only prose contributes to the excerpt. Limit work even for very long posts.
func Excerpt(rendered string) string {
	z := html.NewTokenizer(strings.NewReader(rendered))
	var text strings.Builder
	skip := 0
	for text.Len() < 2048 {
		token := z.Next()
		if token == html.ErrorToken {
			break
		}
		if token == html.TextToken {
			if skip == 0 {
				text.Write(z.Text())
			}
			continue
		}
		name, _ := z.TagName()
		switch string(name) {
		case "pre", "table", "code", "sup":
			if token == html.StartTagToken {
				skip++
			} else if token == html.EndTagToken {
				skip--
			}
		case "p", "div", "br", "hr", "img", "li", "ul", "ol", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6":
			text.WriteByte(' ')
		}
	}
	return shortenExcerpt(text.String())
}

func shortenExcerpt(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	limit := excerptLength
	han := 0
	for _, r := range runes {
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	if han*2 < len(runes) {
		limit = 220
	}
	if len(runes) <= limit {
		return text
	}
	boundary := 0
	for i := limit - 1; i >= 0; i-- {
		r := runes[i]
		if i > limit/2 && (strings.ContainsRune("。！？!?", r) || r == '.' && runes[i+1] == ' ') {
			return string(runes[:i+1])
		}
		if boundary == 0 && (unicode.IsSpace(r) || unicode.Is(unicode.Han, r) || strings.ContainsRune("，、；", r)) {
			boundary = i + 1
		}
	}
	if boundary == 0 {
		return ""
	}
	return strings.TrimSpace(string(runes[:boundary])) + "…"
}
