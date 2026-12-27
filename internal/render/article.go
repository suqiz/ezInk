package render

import (
	"fmt"
	"html/template"
	"strings"
	"time"
	"unicode"

	"ezink/internal/store"
	"golang.org/x/net/html"
)

type Heading struct{ ID, Title, Level string }
type Year struct {
	Label string
	Posts []Post
}

func Language(value string) string {
	if !store.ValidLanguage(value) {
		return "en"
	}
	return value
}

func MakePost(site store.Site, r store.Revision, body string) Post {
	lang := r.Language
	if !store.ValidLanguage(lang) {
		lang = site.Language
	}
	post := Post{Title: r.Title, Kind: r.Kind, Language: Language(lang), Summary: r.Summary, Published: r.Date,
		URL: fmt.Sprintf("/archives/%d", r.PublicID), Date: DisplayDate(r.Date, site.Timezone)}
	if r.Kind == "page" {
		post.URL = "/" + r.Slug
	}
	post.Excerpt = strings.TrimSpace(r.Summary)
	if post.Excerpt == "" {
		post.Excerpt = Excerpt(body)
	}
	if post.Excerpt == "" {
		post.Excerpt = "Read " + r.Title + "."
	}
	t, _ := time.Parse(time.RFC3339, r.Date)
	if zone, e := time.LoadLocation(site.Timezone); e == nil {
		t = t.In(zone)
	}
	post.Year = t.Format("2006")
	post.ShortDate = t.Format("Jan 02")
	post.HTML, post.Headings, post.Image = sections(body)
	for _, cat := range r.Categories {
		post.Categories = append(post.Categories, Category{Slug: cat.Slug, Name: cat.Name})
	}
	return post
}

func GroupYears(posts []Post) []Year {
	var years []Year
	for _, post := range posts {
		n := len(years)
		if n == 0 || years[n-1].Label != post.Year {
			years = append(years, Year{Label: post.Year})
			n++
		}
		years[n-1].Posts = append(years[n-1].Posts, post)
	}
	return years
}

func anchor(text string) string {
	var b strings.Builder
	sep := false
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) {
			if sep && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			sep = false
		} else {
			sep = true
		}
		if b.Len() > 140 {
			break
		}
	}
	if b.Len() == 0 {
		return "section"
	}
	return b.String()
}

// Assign anchors after sanitization. Existing footnote IDs and the layout's
// own anchors share the same namespace, including duplicate section names.
func sections(body string) (template.HTML, []Heading, string) {
	if !strings.Contains(body, "<h2") && !strings.Contains(body, "<h3") && !strings.Contains(body, "<img") {
		return template.HTML(body), nil, ""
	}
	z := html.NewTokenizer(strings.NewReader(body))
	var headings []Heading
	var text strings.Builder
	var level, image string
	var start, offset int
	var positions []int
	skip := 0
	used := map[string]bool{"top": true, "content": true}
	for tt := z.Next(); tt != html.ErrorToken; tt = z.Next() {
		offset += len(z.Raw())
		if tt == html.TextToken && level != "" {
			text.Write(z.Text())
			continue
		}
		if tt != html.StartTagToken && tt != html.EndTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		for _, a := range tok.Attr {
			if a.Key == "id" {
				used[a.Val] = true
			}
			if tok.Data == "img" && a.Key == "src" && image == "" && strings.HasPrefix(a.Val, "/media/") {
				image = a.Val
			}
		}
		if tok.Data == "blockquote" || tok.Data == "pre" || tok.Data == "table" {
			if tt == html.StartTagToken {
				skip++
			} else if tt == html.EndTagToken {
				skip--
			}
		}
		if skip != 0 {
			continue
		}
		if tt == html.StartTagToken && (tok.Data == "h2" || tok.Data == "h3") {
			level = tok.Data
			text.Reset()
			start = offset - len(z.Raw()) + 3
		}
		if tt == html.EndTagToken && tok.Data == level {
			title := strings.Join(strings.Fields(text.String()), " ")
			if title != "" {
				headings = append(headings, Heading{Title: title, Level: level})
				positions = append(positions, start)
			}
			level = ""
		}
	}
	if len(headings) == 0 {
		return template.HTML(body), nil, image
	}
	var out strings.Builder
	prev := 0
	nextSuffix := make(map[string]int)
	for i, h := range headings {
		pos := positions[i]
		base := anchor(h.Title)
		id := base
		for n := max(2, nextSuffix[base]); used[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
			nextSuffix[base] = n + 1
		}
		used[id] = true
		headings[i].ID = id
		out.WriteString(body[prev:pos])
		fmt.Fprintf(&out, ` id="%s"`, id)
		prev = pos
	}
	out.WriteString(body[prev:])
	return template.HTML(out.String()), headings, image
}
