package publish

import (
	"bytes"
	"encoding/xml"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	"ezink/internal/render"
	"ezink/internal/store"
)

type rss struct {
	XMLName xml.Name `xml:"rss"`
	Version string   `xml:"version,attr"`
	Channel channel  `xml:"channel"`
}
type channel struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	Description string `xml:"description"`
	Items       []item `xml:"item"`
}
type item struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	Published   string `xml:"pubDate,omitempty"`
}
type sitemap struct {
	XMLName xml.Name `xml:"urlset"`
	XMLNS   string   `xml:"xmlns,attr"`
	URLs    []mapURL `xml:"url"`
}
type mapURL struct {
	Loc string `xml:"loc"`
}

func xmlBytes(v any) ([]byte, error) {
	b, e := xml.MarshalIndent(v, "", "  ")
	if e != nil {
		return nil, e
	}
	b = append([]byte(xml.Header), b...)
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		_, e = d.Token()
		if e != nil {
			break
		}
	}
	if e != io.EOF {
		return nil, e
	}
	return b, nil
}

var responsiveAttrs = regexp.MustCompile(` srcset="[^"]*" sizes="[^"]*"`)

func writeFeeds(base string, site store.Site, posts []render.Post, route func(string, string, []byte) error) error {
	feed := rss{Version: "2.0", Channel: channel{Title: site.Title, Link: base + "/", Description: site.Subtitle}}
	if site.FeedLimit > 0 && site.FeedLimit < len(posts) {
		posts = posts[:site.FeedLimit]
	}
	for _, p := range posts {
		body := responsiveAttrs.ReplaceAllString(string(p.HTML), "")
		if site.FeedMode == "summary" {
			body = p.Excerpt
		}
		body = strings.ReplaceAll(body, `src="/`, `src="`+base+"/")
		body = strings.ReplaceAll(body, `href="/`, `href="`+base+"/")
		date := ""
		if t, e := time.Parse(time.RFC3339, p.Published); e == nil {
			date = t.Format(time.RFC1123Z)
		}
		feed.Channel.Items = append(feed.Channel.Items, item{p.Title, base + p.URL, base + p.URL, body, date})
	}
	b, e := xmlBytes(feed)
	if e != nil {
		return e
	}
	if e = route("/feed", "feed.xml", b); e != nil {
		return e
	}
	return nil
}
func writeSitemap(base string, routes map[string]string, route func(string, string, []byte) error) error {
	var paths []string
	for p, f := range routes {
		if strings.HasSuffix(f, ".html") && !strings.HasPrefix(p, "/assets/") {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	sm := sitemap{XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, p := range paths {
		sm.URLs = append(sm.URLs, mapURL{base + p})
	}
	b, e := xmlBytes(sm)
	if e != nil {
		return e
	}
	if e = route("/sitemap.xml", "sitemap.xml", b); e != nil {
		return e
	}
	if e = route("/wp-sitemap.xml", "wp-sitemap.xml", b); e != nil {
		return e
	}
	return nil
}
