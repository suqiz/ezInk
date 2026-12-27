package web

import (
	"net/http"

	"ezink/internal/publish"
)

func (a *App) releasesGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Releases")
	p.Keep = 20
	if r.URL.Query().Has("keep") {
		p.Keep = int(num(r.URL.Query().Get("keep")))
		p.Cleanup = true
	}
	var plan publish.Plan
	var e error
	if p.Cleanup {
		plan, e = a.Publisher.Retention(p.Keep)
	} else {
		plan, e = a.releaseList()
	}
	if e != nil {
		fail(w, e)
		return
	}
	loc, e := a.siteTime(&p)
	if e != nil {
		fail(w, e)
		return
	}
	for i := range plan.Releases {
		plan.Releases[i].Created = displayTime(plan.Releases[i].Created, loc)
	}
	p.Plan = plan
	p.Version = versionLabel()
	a.show(w, "releases", p)
}
func (a *App) protect(w http.ResponseWriter, r *http.Request) {
	if e := a.Publisher.Protect(r.FormValue("id"), r.FormValue("protect") == "1"); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/releases", 303)
}
func (a *App) cleanup(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("confirm") != "yes" {
		http.Error(w, "Confirm cleanup first", 400)
		return
	}
	if e := a.Publisher.Prune(int(num(r.FormValue("keep"))), r.FormValue("token")); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/releases", 303)
}
func (a *App) rollback(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("from") == "" || r.FormValue("confirm") != "yes" {
		http.Error(w, "Review and confirm the rollback first", http.StatusBadRequest)
		return
	}
	if e := a.Publisher.RollbackFrom(r.FormValue("id"), r.FormValue("from")); e != nil {
		fail(w, e)
		return
	}
	http.Redirect(w, r, "/admin/releases", 303)
}
