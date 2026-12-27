package publish

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"ezink/internal/buildinfo"
	"ezink/internal/render"
)

// markdownCache is disposable and bounded. Release and theme preview use separate caches. A result is admitted only
// when the resolver was never called: media
// output depends on mutable derivatives and must still be resolved each build.
// The render version versions parser, sanitizer and output behavior.
type markdownCache struct {
	mu           sync.Mutex
	entries      map[string]*list.Element
	order        list.List
	size         int
	hits, misses int64
}
type markdownEntry struct {
	key, html string
	size      int
}

const markdownCacheLimit = 32 << 20

func (c *markdownCache) render(body string, resolve func(string) (render.Image, error)) (string, error) {
	key := sum([]byte(body)) + ":" + strconv.Itoa(buildinfo.Render)
	c.mu.Lock()
	if elem := c.entries[key]; elem != nil {
		c.order.MoveToFront(elem)
		c.hits++
		v := elem.Value.(markdownEntry).html
		c.mu.Unlock()
		return v, nil
	}
	c.misses++
	c.mu.Unlock()
	resolved := false
	value, err := render.MarkdownResponsive(body, func(id string) (render.Image, error) { resolved = true; return resolve(id) })
	if err != nil || resolved {
		return value, err
	}
	size := len(key) + len(value)
	if size > markdownCacheLimit {
		return value, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*list.Element)
	}
	if old := c.entries[key]; old != nil {
		c.order.MoveToFront(old)
		return value, nil
	}
	for c.size+size > markdownCacheLimit {
		e := c.order.Back()
		v := e.Value.(markdownEntry)
		delete(c.entries, v.key)
		c.size -= v.size
		c.order.Remove(e)
	}
	c.entries[key] = c.order.PushFront(markdownEntry{key, value, size})
	c.size += size
	return value, nil
}

// pageRenderer hashes every field available to a theme, the template name,
// theme source/assets hash and render version. This includes neighboring posts,
// complete list bodies, metadata, navigation and base URL. A prior manifest is
// trusted only after Current verifies it; its bytes must also match the digest.
// Older manifests have no input fingerprints and therefore fall back to render.
type pageRenderer struct {
	manifest, previous *Manifest
	previousRoot       string
	theme              *render.Theme
	full               bool
}

// Stream list entries individually. An archive exposes every body twice,
// through Posts and Years, and marshaling the whole view would buffer both.
func (c pageRenderer) fingerprint(name string, v render.View) (string, error) {
	posts, years := v.Posts, v.Years
	v.Posts, v.Years = nil, nil
	h := sha256.New()
	enc := json.NewEncoder(h)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(struct {
		Version          int
		Theme, CSS, Name string
		View             render.View
	}{buildinfo.Render, c.theme.Prefix, c.theme.CSS, name, v}); err != nil {
		return "", err
	}
	// Each JSON value is newline-delimited. Keep nil distinct from an
	// empty slice because a custom template can distinguish the two.
	writePosts := func(items []render.Post) error {
		if items == nil {
			return enc.Encode(nil)
		}
		if err := enc.Encode(len(items)); err != nil {
			return err
		}
		for i := range items {
			if err := enc.Encode(&items[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if err := writePosts(posts); err != nil {
		return "", err
	}
	if years != nil {
		if err := enc.Encode(len(years)); err != nil {
			return "", err
		}
		for _, year := range years {
			if err := enc.Encode(year.Label); err != nil {
				return "", err
			}
			if err := writePosts(year.Posts); err != nil {
				return "", err
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func (c pageRenderer) execute(name, file string, v render.View) ([]byte, error) {
	fingerprint, err := c.fingerprint(name, v)
	if err != nil {
		return nil, err
	}
	if c.manifest.PageInputs != nil {
		c.manifest.PageInputs[file] = fingerprint
	}
	if !c.full && c.previous != nil && c.previous.RenderVersion == buildinfo.Render && c.previous.PageInputs[file] == fingerprint && safeFile(file) {
		if b, e := os.ReadFile(filepath.Join(c.previousRoot, filepath.FromSlash(file))); e == nil && sum(b) == c.previous.Files[file] {
			return b, nil
		}
	}
	return c.theme.Execute(name, v)
}
