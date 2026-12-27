package render

import (
	"strings"
	"testing"
)

func TestStandaloneImageCaption(t *testing.T) {
	resolve := func(string) (Image, error) {
		return Image{URL: "/media/test.png", Width: 40, Height: 20}, nil
	}
	result, err := MarkdownResponsive(`![River](media:abc "caption: Water & light")`, resolve)
	if err != nil || !strings.Contains(result, "<figure>") || !strings.Contains(result, "<figcaption>Water &amp; light</figcaption>") {
		t.Fatal(result, err)
	}
	inline, err := MarkdownResponsive(`A ![River](media:abc "caption: Water") view.`, resolve)
	if err != nil || strings.Contains(inline, "<figure>") {
		t.Fatal(inline, err)
	}
}
