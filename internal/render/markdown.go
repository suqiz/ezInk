package render

import (
	"bytes"
	"fmt"
	"golang.org/x/net/html"
	stdhtml "html"
	"io"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var sanitizer = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	// Alt is text. The sanitizer still escapes it as an HTML attribute.
	p.AllowAttrs("alt").Matching(regexp.MustCompile(`(?s)^.*$`)).OnElements("img")
	p.AllowAttrs("title").OnElements("img")
	return p
}()

var standaloneImage = regexp.MustCompile(`<p>(<img [^>]+>)</p>`)

// Markdown resolves private media references before rendering. The resolver
// returns an authenticated preview URL or a public release URL.
func Markdown(body string, resolve func(string) (string, error)) (string, error) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote),
		goldmark.WithParserOptions(parser.WithInlineParsers(util.Prioritized(scriptParser{}, 100))),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(util.Prioritized(scriptRenderer{}, 100))))
	source := []byte(body)
	doc := md.Parser().Parse(text.NewReader(source))
	var failure error
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		var dest *[]byte
		switch v := n.(type) {
		case *ast.Image:
			dest = &v.Destination
		case *ast.Link:
			dest = &v.Destination
		}
		if dest != nil {
			d := string(*dest)
			if strings.HasPrefix(d, "media:") {
				path, e := resolve(strings.TrimPrefix(d, "media:"))
				if e != nil {
					failure = e
					return ast.WalkStop, nil
				}
				*dest = []byte(path)
			} else if _, ok := n.(*ast.Image); ok {
				failure = fmt.Errorf("images must use an uploaded media reference")
				return ast.WalkStop, nil
			}
		}
		return ast.WalkContinue, nil
	})
	if failure != nil {
		return "", failure
	}
	var out bytes.Buffer
	if e := md.Renderer().Render(&out, source, doc); e != nil {
		return "", e
	}
	return sanitizer.Sanitize(out.String()), nil
}

func ImageSizes(width int) string {
	if width < 704 {
		return fmt.Sprintf("(max-width: %dpx) calc(100vw - 36px), %dpx", width+36, width)
	}
	return "(max-width: 752px) calc(100vw - 40px), 704px"
}

// Image describes trusted, locally served derivatives for a media reference.
type Image struct {
	URL, SrcSet, Sizes string
	Width, Height      int
}

func MarkdownResponsive(body string, resolve func(string) (Image, error)) (string, error) {
	images := map[string]Image{}
	rendered, e := Markdown(body, func(id string) (string, error) {
		im, e := resolve(id)
		if e != nil {
			return "", e
		}
		images[im.URL] = im
		return im.URL, nil
	})
	if e != nil {
		return "", e
	}
	z := html.NewTokenizer(strings.NewReader(rendered))
	var out strings.Builder
	first := true
	for {
		t := z.Next()
		if t == html.ErrorToken {
			if z.Err() != io.EOF {
				return "", z.Err()
			}
			break
		}
		if t != html.StartTagToken && t != html.SelfClosingTagToken {
			out.Write(z.Raw())
			continue
		}
		tok := z.Token()
		if tok.Data != "img" {
			out.WriteString(tok.String())
			continue
		}
		var src, alt, title string
		for _, a := range tok.Attr {
			switch a.Key {
			case "src":
				src = a.Val
			case "alt":
				alt = a.Val
			case "title":
				title = a.Val
			}
		}
		im, ok := images[src]
		if !ok {
			return "", fmt.Errorf("unrecognized image")
		}
		loading := "lazy"
		if first {
			loading = "eager"
			first = false
		}
		fmt.Fprintf(&out, `<img src="%s" alt="%s" width="%d" height="%d" loading="%s" decoding="async"`, stdhtml.EscapeString(im.URL), stdhtml.EscapeString(alt), im.Width, im.Height, loading)
		if title != "" {
			fmt.Fprintf(&out, ` title="%s"`, stdhtml.EscapeString(title))
		}
		if im.SrcSet != "" {
			fmt.Fprintf(&out, ` srcset="%s" sizes="%s"`, stdhtml.EscapeString(im.SrcSet), stdhtml.EscapeString(im.Sizes))
		}
		out.WriteString(">")
	}
	// A standalone Markdown image with a "caption: " title gets a visible
	// caption. Ordinary image titles and inline images retain their semantics.
	result := standaloneImage.ReplaceAllStringFunc(out.String(), func(paragraph string) string {
		tag := standaloneImage.FindStringSubmatch(paragraph)[1]
		z := html.NewTokenizer(strings.NewReader(tag))
		if z.Next() != html.StartTagToken {
			return paragraph
		}
		for _, attr := range z.Token().Attr {
			if attr.Key == "title" && strings.HasPrefix(attr.Val, "caption: ") {
				return "<figure>" + tag + "<figcaption>" + stdhtml.EscapeString(strings.TrimPrefix(attr.Val, "caption: ")) + "</figcaption></figure>"
			}
		}
		return paragraph
	})
	return result, nil
}
