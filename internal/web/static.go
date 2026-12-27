package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type programAsset struct {
	data       []byte
	tag        string
	immutable  bool
	compressed func() ([]byte, string)
}

// Only the fixed set of embedded assets is cached. The two admin URLs for
// each file share the same lazy compressed representation.
func newProgramAsset(data []byte) programAsset {
	return programAsset{
		data: data,
		tag:  fmt.Sprintf("%x", sha256.Sum256(data)),
		compressed: sync.OnceValues(func() ([]byte, string) {
			var buf bytes.Buffer
			z := gzip.NewWriter(&buf)
			z.Write(data)
			z.Close()
			return buf.Bytes(), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
		}),
	}
}

func acceptsGzip(r *http.Request) bool {
	for _, value := range r.Header.Values("Accept-Encoding") {
		for _, entry := range strings.Split(value, ",") {
			coding, params, err := mime.ParseMediaType(strings.TrimSpace(entry))
			if err != nil || coding != "gzip" {
				continue
			}
			q, ok := params["q"]
			if !ok {
				return true
			}
			quality, err := strconv.ParseFloat(q, 64)
			return err == nil && quality > 0 && quality <= 1
		}
	}
	return false
}

func (asset programAsset) serve(w http.ResponseWriter, r *http.Request, modified time.Time) {
	w.Header().Add("Vary", "Accept-Encoding")
	data, tag := asset.data, asset.tag
	if r.Header.Get("Range") == "" && acceptsGzip(r) {
		data, tag = asset.compressed()
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	}
	w.Header().Set("ETag", `"`+tag+`"`)
	http.ServeContent(w, r, path.Base(r.URL.Path), modified, bytes.NewReader(data))
}

func (a *App) asset(w http.ResponseWriter, r *http.Request) {
	asset, ok := a.staticAssets[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if asset.immutable {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	typ := "text/javascript; charset=utf-8"
	if strings.HasSuffix(r.URL.Path, ".svg") {
		typ = "image/svg+xml"
	}
	if strings.HasSuffix(r.URL.Path, ".css") {
		typ = "text/css; charset=utf-8"
	}
	w.Header().Set("Content-Type", typ)
	asset.serve(w, r, time.Time{})
}
func (a *App) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "Method not allowed", 405)
		return
	}
	route := r.URL.Path
	file, e := a.Publisher.OpenPublic(route)
	if e != nil {
		http.Error(w, "Site unavailable", 503)
		return
	}
	if file.Redirect {
		http.Redirect(w, r, strings.TrimSuffix(route, "/"), 308)
		return
	}
	defer file.Close()
	if file.Missing {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(404)
		if r.Method != "HEAD" {
			io.Copy(w, file.File)
		}
		return
	}
	f := file.Name
	if f == "feed.xml" || strings.HasSuffix(f, "sitemap.xml") {
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	} else if typ := mime.TypeByExtension(filepath.Ext(f)); typ != "" {
		w.Header().Set("Content-Type", typ)
	}
	w.Header().Set("ETag", `"`+file.Digest+`"`)
	if strings.HasPrefix(route, "/assets/") || strings.HasPrefix(route, "/media/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	st, e := file.Stat()
	if e != nil {
		http.Error(w, "Release unavailable", 503)
		return
	}
	// Never substitute the bundled stylesheet for a custom or historical
	// release unless its verified digest matches the exact embedded bytes.
	if strings.HasPrefix(route, "/assets/") && strings.HasSuffix(f, ".css") && file.Digest == a.themeCSS.tag {
		a.themeCSS.serve(w, r, st.ModTime())
		return
	}
	http.ServeContent(w, r, filepath.Base(f), st.ModTime(), file.File)
}
