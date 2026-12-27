package importwp

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ezink/internal/media"
	"ezink/internal/store"
)

type wxr struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Link  string   `xml:"link"`
		Base  string   `xml:"base_site_url"`
		Items []wpItem `xml:"item"`
	} `xml:"channel"`
}
type wpItem struct {
	Title      string       `xml:"title"`
	Link       string       `xml:"link"`
	ID         string       `xml:"post_id"`
	Kind       string       `xml:"post_type"`
	Status     string       `xml:"status"`
	Slug       string       `xml:"post_name"`
	Date       string       `xml:"post_date"`
	GMT        string       `xml:"post_date_gmt"`
	Body       string       `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Summary    string       `xml:"http://wordpress.org/export/1.2/excerpt/ encoded"`
	Attachment string       `xml:"attachment_url"`
	Categories []wpCategory `xml:"category"`
	Meta       []struct {
		Key   string `xml:"meta_key"`
		Value string `xml:"meta_value"`
	} `xml:"postmeta"`
}
type wpCategory struct {
	Domain string `xml:"domain,attr"`
	Slug   string `xml:"nicename,attr"`
	Name   string `xml:",chardata"`
}
type Entry struct {
	SourceURL      string   `json:"source_url"`
	TargetURL      string   `json:"target_url,omitempty"`
	Title          string   `json:"title"`
	Date           string   `json:"date,omitempty"`
	Kind           string   `json:"kind"`
	Status         string   `json:"status"`
	BodyComparison string   `json:"body_comparison,omitempty"`
	Images         []string `json:"images,omitempty"`
	Links          []string `json:"links,omitempty"`
	Warnings       []string `json:"warnings,omitempty"`
}
type Report struct {
	Source  string  `json:"source"`
	Applied bool    `json:"applied"`
	Entries []Entry `json:"entries"`
}
type Options struct {
	Uploads, Timezone string
	Apply             bool
	Store             *store.Store
}
type attachment struct {
	id, rel, digest, mediaID string
	valid                    bool
	problem                  string
}

func Run(reader io.Reader, opt Options) (Report, error) {
	var report Report
	limited := &io.LimitedReader{R: reader, N: (64 << 20) + 1}
	var doc wxr
	dec := xml.NewDecoder(limited)
	if e := dec.Decode(&doc); e != nil {
		return report, fmt.Errorf("invalid WXR: %w", e)
	}
	if limited.N <= 0 {
		return report, fmt.Errorf("WXR exceeds 64 MiB")
	}
	if opt.Apply && opt.Store == nil {
		return report, fmt.Errorf("apply requires an instance")
	}
	base := doc.Channel.Base
	if base == "" {
		base = doc.Channel.Link
	}
	u, e := url.Parse(base)
	if e != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.RawQuery != "" || u.Fragment != "" {
		return report, fmt.Errorf("WXR requires a valid source site URL")
	}
	report.Source = strings.TrimSuffix(u.String(), "/")
	report.Applied = opt.Apply
	zone, e := time.LoadLocation(opt.Timezone)
	if e != nil || opt.Timezone == "" {
		return report, fmt.Errorf("invalid source timezone")
	}
	seen := map[string]bool{}
	links := map[string]string{}
	for _, it := range doc.Channel.Items {
		if it.Kind != "post" && it.Kind != "page" && it.Kind != "attachment" {
			continue
		}
		if n, e := strconv.ParseInt(it.ID, 10, 64); e != nil || n <= 0 || seen[it.ID] {
			return report, fmt.Errorf("invalid or duplicate source ID")
		}
		seen[it.ID] = true
		if it.Kind == "post" || it.Kind == "page" {
			target := fmt.Sprintf("/archives/%s", it.ID)
			if it.Kind == "page" {
				target = "/" + it.Slug
			}
			if it.Link != "" {
				links[key(it.Link)] = target
			}
			links[key(report.Source+"/?p="+it.ID)] = target
		}
	}
	byURL := map[string]*attachment{}
	for _, it := range doc.Channel.Items {
		if it.Kind != "attachment" {
			continue
		}
		a := &attachment{id: it.ID}
		for _, m := range it.Meta {
			if m.Key == "_wp_attached_file" {
				a.rel = m.Value
			}
		}
		if a.rel == "" {
			if x, e := url.Parse(it.Attachment); e == nil {
				_, a.rel, _ = strings.Cut(x.Path, "/wp-content/uploads/")
			}
		}
		ent := Entry{SourceURL: it.Attachment, Title: it.Title, Kind: "attachment", Status: "ready"}
		data, err := readUpload(opt.Uploads, a.rel)
		if err == nil {
			err = media.Validate(filepath.Base(a.rel), bytes.NewReader(data))
		}
		if err != nil {
			a.problem = err.Error()
			ent.Status = "blocked"
			ent.Warnings = append(ent.Warnings, a.problem)
		} else {
			a.digest = hash(data)
			a.mediaID = hash([]byte(report.Source + ":" + it.ID + ":" + a.digest))[:32]
			a.valid = true
			if opt.Apply {
				old, mid, err := opt.Store.SourceMedia(report.Source, it.ID)
				if err != nil && err != sql.ErrNoRows {
					return report, err
				}
				if err == nil && old == a.digest {
					a.mediaID = mid
				} else {
					m, err := media.Upload(opt.Store, filepath.Base(a.rel), bytes.NewReader(data))
					if err != nil {
						return report, err
					}
					a.mediaID = m.ID
					if err = opt.Store.MapSourceMedia(report.Source, it.ID, a.digest, m.ID); err != nil {
						return report, err
					}
				}
				ent.Status = "imported"
			}
		}
		if it.Attachment != "" {
			byURL[key(it.Attachment)] = a
		}
		if a.rel != "" {
			byURL["upload:"+a.rel] = a
		}
		report.Entries = append(report.Entries, ent)
	}
	findAttachment := func(raw string) *attachment {
		a := byURL[key(raw)]
		if a == nil {
			if x, e := url.Parse(raw); e == nil {
				if _, rel, ok := strings.Cut(x.Path, "/wp-content/uploads/"); ok {
					a = byURL["upload:"+rel]
				}
			}
		}
		return a
	}
	lookup := func(raw string) (string, bool) {
		a := findAttachment(raw)
		if a == nil || !a.valid {
			return "", false
		}
		return a.mediaID, true
	}
	pageSlugs := map[string]string{}
	if opt.Store != nil {
		cs, e := opt.Store.Contents()
		if e != nil {
			return report, e
		}
		for _, c := range cs {
			if c.Kind == "page" {
				r, e := opt.Store.Revision(c.Current)
				if e != nil {
					return report, e
				}
				pageSlugs[r.Slug] = fmt.Sprint(c.ID)
			}
		}
	}
	for _, it := range doc.Channel.Items {
		if it.Kind != "post" && it.Kind != "page" {
			continue
		}
		entry := Entry{SourceURL: it.Link, Title: it.Title, Kind: it.Kind, Status: "ready", BodyComparison: "HTML converted to Markdown; review rendered semantics"}
		if it.Status != "publish" && it.Status != "draft" {
			entry.Status = "skipped"
			entry.Warnings = append(entry.Warnings, "source status "+it.Status)
			report.Entries = append(report.Entries, entry)
			continue
		}
		date, err := time.Parse("2006-01-02 15:04:05", it.GMT)
		if err != nil || strings.HasPrefix(it.GMT, "0000") {
			date, err = time.ParseInLocation("2006-01-02 15:04:05", it.Date, zone)
			entry.Warnings = append(entry.Warnings, "used configured source timezone for local date")
		}
		if err != nil || date.Year() < 1970 {
			entry.Status = "blocked"
			entry.Warnings = append(entry.Warnings, "invalid date")
			report.Entries = append(report.Entries, entry)
			continue
		}
		entry.Date = date.UTC().Format(time.RFC3339)
		slug := it.Slug
		if slug == "" && it.Kind == "post" {
			slug = "post-" + it.ID
		}
		publicID, _ := strconv.ParseInt(it.ID, 10, 64)
		entry.TargetURL = fmt.Sprintf("/archives/%d", publicID)
		if it.Kind == "page" {
			entry.TargetURL = "/" + slug
		}
		itemBase := u
		if it.Link != "" {
			if x, e := url.Parse(it.Link); e == nil {
				itemBase = u.ResolveReference(x)
			}
		}
		conv := converter{base: itemBase, links: links, image: lookup}
		body, err := conv.convert(it.Body)
		entry.Warnings = append(entry.Warnings, conv.warnings...)
		entry.Images = conv.images
		entry.Links = conv.linksSeen
		if err != nil || conv.missing {
			entry.Status = "blocked"
			report.Entries = append(report.Entries, entry)
			continue
		}
		in := store.Input{Kind: it.Kind, Title: it.Title, Slug: slug, Body: body, Language: "en", Date: entry.Date}
		if err = in.Validate(); err != nil {
			entry.Status = "blocked"
			entry.Warnings = append(entry.Warnings, err.Error())
			report.Entries = append(report.Entries, entry)
			continue
		}
		raw, _ := json.Marshal(it)
		h := sha256.New()
		h.Write([]byte("conversion-v2\x00"))
		h.Write(raw)
		for _, raw := range conv.images {
			if a := findAttachment(raw); a != nil {
				h.Write([]byte(a.digest))
			}
		}
		src := store.Source{Source: report.Source, Kind: it.Kind, ID: it.ID, Digest: hex.EncodeToString(h.Sum(nil))}
		var contentID int64
		if opt.Store != nil {
			mapping, err := opt.Store.SourceMapping(src)
			if err == nil {
				contentID = mapping.ContentID
				c, err := opt.Store.Content(contentID)
				if err != nil || c.Current != mapping.Baseline {
					entry.Status = "conflict"
					entry.Warnings = append(entry.Warnings, "local content changed or was trashed")
				} else if mapping.Digest == src.Digest {
					entry.Status = "unchanged"
				} else {
					in.Baseline = c.Current
				}
			} else if err != sql.ErrNoRows {
				return report, err
			} else {
				exists, err := opt.Store.PublicIDExists(publicID)
				if err != nil {
					return report, err
				}
				if exists {
					entry.Status = "conflict"
					entry.Warnings = append(entry.Warnings, "public ID already exists")
				}
			}
		}
		if it.Kind == "page" {
			if owner, ok := pageSlugs[slug]; ok && owner != fmt.Sprint(contentID) && owner != "source:"+it.ID {
				entry.Status = "conflict"
				entry.Warnings = append(entry.Warnings, "page slug already exists")
			}
		}
		if entry.Status == "ready" && it.Kind == "page" {
			if contentID != 0 {
				pageSlugs[slug] = fmt.Sprint(contentID)
			} else {
				pageSlugs[slug] = "source:" + it.ID
			}
		}
		if opt.Apply && entry.Status == "ready" {
			cats, err := opt.Store.Categories()
			if err != nil {
				return report, err
			}
			catIDs := map[string]int64{}
			for _, c := range cats {
				catIDs[c.Slug] = c.ID
			}
			for _, c := range it.Categories {
				if c.Domain != "category" || it.Kind != "post" {
					continue
				}
				if !store.ValidSlug(c.Slug) || strings.TrimSpace(c.Name) == "" {
					entry.Warnings = append(entry.Warnings, "invalid category")
					continue
				}
				if catIDs[c.Slug] == 0 {
					if err = opt.Store.SaveCategory(0, c.Slug, c.Name); err != nil {
						return report, err
					}
					cats, err = opt.Store.Categories()
					if err != nil {
						return report, err
					}
					for _, x := range cats {
						catIDs[x.Slug] = x.ID
					}
				}
				in.Categories = append(in.Categories, catIDs[c.Slug])
			}
			_, _, err = opt.Store.ImportSave(contentID, in, publicID, src)
			if err != nil {
				return report, fmt.Errorf("import source ID %s: %w", it.ID, err)
			}
			entry.Status = "imported"
		}
		report.Entries = append(report.Entries, entry)
	}
	return report, nil
}
func hash(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func readUpload(root, rel string) ([]byte, error) {
	if root == "" || rel == "" || !pathValid(rel) {
		return nil, fmt.Errorf("invalid or missing attachment path")
	}
	base, e := filepath.Abs(root)
	if e != nil {
		return nil, e
	}
	base, e = filepath.EvalSymlinks(base)
	if e != nil {
		return nil, fmt.Errorf("uploads directory unavailable")
	}
	p := filepath.Join(base, filepath.FromSlash(rel))
	real, e := filepath.EvalSymlinks(p)
	if e != nil || real != p {
		return nil, fmt.Errorf("attachment missing or symlink rejected")
	}
	info, e := os.Stat(p)
	if e != nil || !info.Mode().IsRegular() || info.Size() > media.MaxBytes {
		return nil, fmt.Errorf("invalid attachment file")
	}
	f, e := os.Open(p)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, media.MaxBytes+1))
	if e != nil || len(b) > media.MaxBytes {
		return nil, fmt.Errorf("attachment exceeds limit")
	}
	return b, nil
}
func pathValid(s string) bool {
	return s != "." && s != ".." && !strings.ContainsAny(s, "\\:\x00") && !strings.HasPrefix(s, "/") && path.Clean(s) == s && !strings.HasPrefix(s, "../")
}
