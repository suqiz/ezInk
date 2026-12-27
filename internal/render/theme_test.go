package render_test

import (
	"strings"
	"testing"

	"ezink/internal/render"
)

func TestDefaultThemePostMetadataOmitsAuthor(t *testing.T) {
	theme, err := render.LoadTheme("", "default")
	if err != nil {
		t.Fatal(err)
	}
	post := render.Post{Title: "Post title", Date: "January 2, 2026", Categories: []render.Category{{Slug: "notes", Name: "Notes"}}}
	view := render.View{
		Site:  render.SiteView{Title: "Site", Author: "Unique Author Name"},
		Post:  post,
		Posts: []render.Post{post},
	}
	for _, name := range []string{"list", "single"} {
		t.Run(name, func(t *testing.T) {
			output, err := theme.Execute(name, view)
			if err != nil {
				t.Fatal(err)
			}
			html := string(output)
			if strings.Contains(html, view.Site.Author) {
				t.Error("post displays site author")
			}
			for _, want := range []string{post.Date, "/archives/category/notes"} {
				if !strings.Contains(html, want) {
					t.Errorf("missing %q", want)
				}
			}
		})
	}
}
