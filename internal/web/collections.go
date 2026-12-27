package web

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (a *App) collectionsGet(w http.ResponseWriter, r *http.Request) {
	list, e := a.Store.Collections()
	if e != nil {
		fail(w, e)
		return
	}
	if r.URL.Query().Get("format") == "json" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(list)
		return
	}
	p := basePage(r, "Manage collections")
	p.Collections = list
	a.show(w, "collections", p)
}
func (a *App) collectionsPost(w http.ResponseWriter, r *http.Request) {
	raw := r.FormValue("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if r.Form.Has("id") && (err != nil || id <= 0) {
		http.Error(w, "Invalid collection.", 400)
		return
	}
	if _, e := a.Store.SaveCollection(id, r.FormValue("name")); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/collections", 303)
}
func (a *App) collectionsDelete(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if e != nil || id <= 0 || r.FormValue("confirm") != "1" {
		http.Error(w, "Confirm collection deletion.", 400)
		return
	}
	if e = a.Store.DeleteCollection(id); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/collections", 303)
}
func (a *App) mediaCollectionsPost(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if !mediaID.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	var ids []int64
	for _, v := range r.Form["collection"] {
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil || n <= 0 {
			http.Error(w, "Invalid collection.", 400)
			return
		}
		ids = append(ids, n)
	}
	if e := a.Store.SetMediaCollections(id, ids); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/media/"+id+"/details?back="+url.QueryEscape(mediaBack(r.FormValue("back"))), 303)
}
func (a *App) mediaBatchCollections(w http.ResponseWriter, r *http.Request) {
	id, e := strconv.ParseInt(r.FormValue("collection"), 10, 64)
	action := r.FormValue("action")
	if action == "remove" {
		back, _ := url.Parse(mediaBack(r.FormValue("back")))
		id, e = strconv.ParseInt(back.Query().Get("collection"), 10, 64)
	}
	if len(r.Form["media"]) > pageSize {
		http.Error(w, "Select images on one page only.", 400)
		return
	}
	if e != nil || id <= 0 || (action != "add" && action != "remove") {
		http.Error(w, "Invalid collection operation.", 400)
		return
	}
	if e = a.Store.ChangeCollectionMembers(id, r.Form["media"], action == "add"); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, mediaBack(r.FormValue("back")), 303)
}
