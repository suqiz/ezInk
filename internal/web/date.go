package web

import (
	"fmt"
	"net/http"
	"time"
)

const wallTime = "2006-01-02T15:04:05"

func (a *App) formDate(r *http.Request) (time.Time, error) {
	value := r.FormValue("date")
	if len(value) == 16 {
		value += ":00"
	}
	zone := r.FormValue("zone")
	if zone == "" {
		zone = "UTC"
	} else {
		site, e := a.Store.Site(false)
		if e != nil {
			return time.Time{}, e
		}
		if zone != site.Timezone {
			return time.Time{}, fmt.Errorf("site time zone changed. Reload before saving")
		}
	}
	loc, e := time.LoadLocation(zone)
	if e != nil {
		return time.Time{}, e
	}
	t, e := time.ParseInLocation(wallTime, value, loc)
	if e != nil || t.Format(wallTime) != value {
		return time.Time{}, fmt.Errorf("invalid publication time in %s", zone)
	}
	// Preserve the exact instant for an unchanged time during a DST fold.
	if original := num(r.FormValue("baseline")); original != 0 {
		var date string
		cid := id(r)
		if r.URL.Path == "/admin/site-preview" {
			cid = num(r.FormValue("content_id"))
		}
		if e = a.Store.DB.QueryRow("SELECT date FROM revisions WHERE id=? AND content_id=?", original, cid).Scan(&date); e != nil {
			return time.Time{}, e
		}
		old, e := time.Parse(time.RFC3339, date)
		if e == nil && old.In(loc).Format(wallTime) == value {
			return old.UTC(), nil
		}
	}
	// Newly entered ambiguous wall times use the earlier occurrence.
	_, offset := t.Zone()
	for _, delta := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
		_, other := t.Add(delta).Zone()
		alt := t.Add(time.Duration(offset-other) * time.Second)
		if alt.Before(t) && alt.Format(wallTime) == value {
			t = alt
		}
	}
	return t.UTC(), nil
}
