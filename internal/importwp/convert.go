package importwp

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var spaces = regexp.MustCompile("[\\t\\r\\n ]+")
var blocks = regexp.MustCompile("<!--\\s*wp:([a-zA-Z0-9_/-]+)")
var supported = map[string]bool{"paragraph": true, "heading": true, "list": true, "list-item": true, "image": true, "gallery": true, "quote": true, "code": true, "preformatted": true, "group": true, "html": true, "separator": true, "buttons": true, "button": true}

type converter struct {
	base                        *url.URL
	links                       map[string]string
	image                       func(string) (string, bool)
	warnings, images, linksSeen []string
	missing                     bool
}

func key(raw string) string {
	u, e := url.Parse(raw)
	if e != nil {
		return ""
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	if u.Query().Get("p") == "" {
		u.RawQuery = ""
	} else {
		u.RawQuery = "p=" + u.Query().Get("p")
	}
	u.Path = strings.TrimSuffix(u.Path, "/")
	return u.String()
}
func attr(n *html.Node, k string) string {
	for _, a := range n.Attr {
		if a.Key == k {
			return a.Val
		}
	}
	return ""
}
func rawText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		b.WriteString(rawText(c))
	}
	return b.String()
}
func escape(s string) string {
	tick := string(rune(96))
	return strings.NewReplacer("\\", "\\\\", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "\\<", ">", "\\>", "#", "\\#", tick, "\\"+tick).Replace(s)
}
func destination(s string) string {
	return "<" + strings.NewReplacer("<", "%3C", ">", "%3E", " ", "%20", "\n", "%0A", "\r", "%0D").Replace(s) + ">"
}
func (c *converter) link(raw string) (string, bool) {
	u, e := url.Parse(raw)
	if e != nil {
		return "", false
	}
	if c.base != nil {
		u = c.base.ResolveReference(u)
	}
	if target, ok := c.links[key(u.String())]; ok {
		if u.Fragment != "" {
			target += "#" + u.Fragment
		}
		return target, true
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "mailto" {
		return "", false
	}
	if u.User != nil {
		return "", false
	}
	return u.String(), true
}
func (c *converter) children(n *html.Node) string {
	var b strings.Builder
	for x := n.FirstChild; x != nil; x = x.NextSibling {
		b.WriteString(c.node(x))
	}
	return b.String()
}
func (c *converter) node(n *html.Node) string {
	if n.Type == html.DocumentNode {
		return c.children(n)
	}
	if n.Type == html.TextNode {
		return escape(spaces.ReplaceAllString(n.Data, " "))
	}
	if n.Type != html.ElementNode {
		return ""
	}
	switch n.Data {
	case "script", "style", "iframe", "object", "embed", "form":
		c.warnings = append(c.warnings, "removed unsafe element "+n.Data)
		return ""
	case "figure":
		var parts []string
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if v := strings.TrimSpace(c.node(x)); v != "" {
				parts = append(parts, v)
			}
		}
		return strings.Join(parts, "\n\n") + "\n\n"
	case "p", "div", "section", "figcaption", "article":
		s := strings.TrimSpace(c.children(n))
		if s == "" {
			return ""
		}
		if n.Data == "figcaption" {
			s = "*" + s + "*"
		}
		return s + "\n\n"
	case "h1", "h2", "h3", "h4", "h5", "h6":
		level, _ := strconv.Atoi(n.Data[1:])
		return strings.Repeat("#", level) + " " + strings.TrimSpace(c.children(n)) + "\n\n"
	case "strong", "b":
		return emphasis(c.children(n), "**")
	case "em", "i":
		return emphasis(c.children(n), "*")
	case "s", "del":
		return emphasis(c.children(n), "~~")
	case "sup", "sub":
		marker := "^"
		if n.Data == "sub" {
			marker = "~"
		}
		value := strings.NewReplacer("}", "）", "{", "（").Replace(rawText(n))
		script := marker + "{" + value + "}"
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if x.Type == html.ElementNode && x.Data == "a" {
				if u, ok := c.link(attr(x, "href")); ok {
					c.linksSeen = append(c.linksSeen, u)
					return "[" + script + "](" + destination(u) + ")"
				}
			}
		}
		return script
	case "a":
		label := c.children(n)
		u, ok := c.link(attr(n, "href"))
		if !ok {
			c.warnings = append(c.warnings, "removed unsafe or invalid link")
			return label
		}
		c.linksSeen = append(c.linksSeen, u)
		return "[" + label + "](" + destination(u) + ")"
	case "img":
		src := attr(n, "src")
		c.images = append(c.images, src)
		id, ok := c.image(src)
		if !ok {
			c.missing = true
			c.warnings = append(c.warnings, "missing image: "+src)
			return ""
		}
		return "![" + escape(attr(n, "alt")) + "](media:" + id + ")"
	case "br":
		return "  \n"
	case "hr":
		return "\n---\n\n"
	case "code":
		tick := string(rune(96))
		s := rawText(n)
		f := tick
		for strings.Contains(s, f) {
			f += tick
		}
		return f + s + f
	case "pre":
		tick := string(rune(96))
		s := strings.TrimSuffix(rawText(n), "\n")
		f := strings.Repeat(tick, 3)
		for strings.Contains(s, f) {
			f += tick
		}
		return f + "\n" + s + "\n" + f + "\n\n"
	case "blockquote":
		s := strings.TrimSpace(c.children(n))
		return "> " + strings.ReplaceAll(s, "\n", "\n> ") + "\n\n"
	case "ul", "ol":
		start := 1
		if v, e := strconv.Atoi(attr(n, "start")); e == nil && v > 0 {
			start = v
		}
		var b strings.Builder
		count := start
		for x := n.FirstChild; x != nil; x = x.NextSibling {
			if x.Type != html.ElementNode || x.Data != "li" {
				continue
			}
			s := strings.TrimSpace(c.children(x))
			prefix := "- "
			if n.Data == "ol" {
				prefix = fmt.Sprintf("%d. ", count)
				count++
			}
			b.WriteString(prefix + strings.ReplaceAll(s, "\n", "\n"+strings.Repeat(" ", len(prefix))) + "\n")
		}
		return b.String() + "\n"
	case "li", "span", "small", "mark":
		return c.children(n)
	case "html", "body":
		return c.children(n)
	case "head", "title", "meta":
		return ""
	default:
		c.warnings = append(c.warnings, "unrecognized HTML element "+n.Data)
		return c.children(n)
	}
}
func (c *converter) convert(body string) (string, error) {
	for _, m := range blocks.FindAllStringSubmatch(body, -1) {
		if !supported[m[1]] {
			c.warnings = append(c.warnings, "unknown Gutenberg block "+m[1])
		}
	}
	doc, e := html.Parse(strings.NewReader(body))
	if e != nil {
		return "", e
	}
	out := strings.TrimSpace(c.node(doc))
	return out + "\n", nil
}

func emphasis(s, marker string) string {
	left := strings.TrimLeftFunc(s, unicode.IsSpace)
	before := s[:len(s)-len(left)]
	middle := strings.TrimRightFunc(left, unicode.IsSpace)
	if middle == "" {
		return s
	}
	return before + marker + middle + marker + left[len(middle):]
}
