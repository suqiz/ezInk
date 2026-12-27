package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ezink/internal/media"
	"ezink/internal/render"
)

func (a *App) mediaPost(w http.ResponseWriter, r *http.Request) {
	f, h, e := r.FormFile("file")
	if e != nil {
		fail(w, e)
		return
	}
	defer f.Close()
	m, duplicate, e := media.UploadChecked(a.Store, h.Filename, f, r.FormValue("copy") == "1")
	if e != nil {
		var pathErr *os.PathError
		if errors.As(e, &pathErr) {
			http.Error(w, "Unable to store image.", 500)
			return
		}
		fail(w, e)
		return
	}
	if duplicate != nil {
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]any{"duplicate": map[string]any{"id": duplicate.ID, "name": duplicate.Original, "width": duplicate.Width, "height": duplicate.Height}})
		} else {
			p := basePage(r, "Matching image")
			p.Duplicate = duplicate
			p.Back = mediaBack(r.FormValue("back"))
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusConflict)
			a.show(w, "media-duplicate", p)
		}
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"id": m.ID})
		return
	}
	http.Redirect(w, r, mediaBack(r.FormValue("back")), 303)
}

var mediaID = regexp.MustCompile("^[a-f0-9]{32}$")

func (a *App) mediaFile(w http.ResponseWriter, r *http.Request) {
	a.serveVariant(w, r, "body", 16000)
}
func (a *App) serveVariant(w http.ResponseWriter, r *http.Request, role string, width int) {
	n := chi.URLParam(r, "id")
	if !mediaID.MatchString(n) {
		http.NotFound(w, r)
		return
	}
	m, e := a.Store.Media(n)
	if e != nil {
		fail(w, e)
		return
	}
	vs, e := a.Store.Variants(m.ID)
	if e != nil {
		fail(w, e)
		return
	}
	v, e := media.Select(vs, role, width)
	if e != nil {
		fail(w, e)
		return
	}
	w.Header().Set("Content-Type", v.MIME)
	http.ServeFile(w, r, filepath.Join(a.Store.Dir, "private", "media", v.Storage))
}
func (a *App) mediaVariant(w http.ResponseWriter, r *http.Request) {
	width, e := strconv.Atoi(chi.URLParam(r, "width"))
	if e != nil || width < 1 || width > 16000 {
		http.NotFound(w, r)
		return
	}
	a.serveVariant(w, r, "body", width)
}
func (a *App) mediaOriginal(w http.ResponseWriter, r *http.Request) {
	n := chi.URLParam(r, "id")
	if !mediaID.MatchString(n) {
		http.NotFound(w, r)
		return
	}
	m, e := a.Store.Media(n)
	if e != nil {
		fail(w, e)
		return
	}
	if !m.OriginalAvailable {
		http.Error(w, "Original upload is unavailable for historical media", 404)
		return
	}
	f, e := os.Open(filepath.Join(a.Store.Dir, "private", "media", m.Storage))
	if e != nil {
		fail(w, e)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": m.Original})
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Cache-Control", "no-store, private")
	st, e := f.Stat()
	if e != nil {
		fail(w, e)
		return
	}
	http.ServeContent(w, r, m.Original, st.ModTime(), f)
}
func (a *App) mediaLibrary(w http.ResponseWriter, r *http.Request) {
	site, e := a.Store.Site(false)
	if e != nil {
		fail(w, e)
		return
	}
	loc, e := time.LoadLocation(site.Timezone)
	if e != nil {
		fail(w, e)
		return
	}
	f, e := mediaFilter(r, loc)
	if e != nil {
		http.Error(w, e.Error(), 400)
		return
	}
	page := int(num(r.URL.Query().Get("page")))
	if page < 0 || page > 1000000 {
		page = 0
	}
	f.Offset = page * pageSize
	f.Limit = pageSize + 1
	f.Recent = r.URL.Query().Get("scope") == "recent"
	if f.Recent {
		f.Sort = "newest"
	}
	if raw, ok := r.URL.Query()["ids"]; ok {
		if len(raw) != 1 || len(raw[0]) > 3300 {
			http.Error(w, "Too many image IDs", 400)
			return
		}
		f.IDs = []string{}
		if raw[0] != "" {
			f.IDs = strings.Split(raw[0], ",")
		}
		if len(f.IDs) > 100 {
			http.Error(w, "Too many image IDs", 400)
			return
		}
		for _, id := range f.IDs {
			if !mediaID.MatchString(id) {
				http.Error(w, "Invalid image ID", 400)
				return
			}
		}
	}
	result, e := a.Store.MediaPage(f)
	if e != nil {
		fail(w, e)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	type entry struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Original string `json:"original"`
		Width    int    `json:"width"`
		Height   int    `json:"height"`
	}
	out := []entry{}
	for _, m := range result.Images {
		name := m.DisplayName
		if name == "" {
			name = m.Original
		}
		out = append(out, entry{m.ID, name, m.Original, m.Width, m.Height})
	}
	w.Header().Set("X-Has-More", strconv.FormatBool(len(out) > pageSize))
	if len(out) > pageSize {
		out = out[:pageSize]
	}
	json.NewEncoder(w).Encode(out)
}
func (a *App) mediaDelete(w http.ResponseWriter, r *http.Request) {
	n := chi.URLParam(r, "id")
	if !mediaID.MatchString(n) {
		http.NotFound(w, r)
		return
	}
	m, e := a.Store.Media(n)
	if e != nil {
		fail(w, e)
		return
	}
	vs, e := a.Store.Variants(n)
	if e != nil {
		fail(w, e)
		return
	}
	usage, e := a.Store.MediaUsage(n)
	if e != nil {
		fail(w, e)
		return
	}
	if usage.Referenced {
		http.Error(w, "Image is referenced by revision history. See image details for the affected content.", 409)
		return
	}
	if usage.Imported {
		http.Error(w, "Image is linked to an import and cannot be deleted.", 409)
		return
	}
	if e = a.Store.DeleteMedia(n); e != nil {
		http.Error(w, "Image could not be deleted. Check import and revision references.", 409)
		return
	}
	if e = media.RemoveFiles(filepath.Join(a.Store.Dir, "private", "media"), m, vs); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, mediaBack(r.FormValue("back")), 303)
}
func (a *App) resolvePreviewImage(id string) (render.Image, error) {
	if !mediaID.MatchString(id) {
		return render.Image{}, fmt.Errorf("invalid media reference")
	}
	m, e := a.Store.Media(id)
	if e != nil {
		return render.Image{}, e
	}
	vs, e := a.Store.Variants(m.ID)
	if e != nil {
		return render.Image{}, e
	}
	var im render.Image
	var candidates []string
	for _, v := range vs {
		if v.Role != "body" {
			continue
		}
		url := fmt.Sprintf("/admin/media/%s/variant/%d", id, v.Width)
		candidates = append(candidates, fmt.Sprintf("%s %dw", url, v.Width))
		im.URL = url
		im.Width = v.Width
		im.Height = v.Height
	}
	if len(candidates) == 0 {
		return im, fmt.Errorf("missing body image")
	}
	im.SrcSet = strings.Join(candidates, ", ")
	im.Sizes = render.ImageSizes(im.Width)
	return im, nil
}
func (a *App) mediaThumbnail(w http.ResponseWriter, r *http.Request) {
	a.serveVariant(w, r, "thumb", 320)
}

func (a *App) mediaMetadataPost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !mediaID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	if e := a.Store.SaveMediaMetadata(id, r.FormValue("display_name"), r.FormValue("description")); e != nil {
		fail(w, e)
		return
	}
	back := mediaBack(r.FormValue("back"))
	http.Redirect(w, r, "/admin/media/"+id+"/details?back="+url.QueryEscape(back), 303)
}
