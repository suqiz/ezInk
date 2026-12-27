package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"

	"ezink/internal/backup"
	"ezink/internal/buildinfo"
	"ezink/internal/publish"
	"ezink/internal/store"
)

type releaseChange struct{ Kind, Action, Title, URL string }
type releaseDiff struct {
	From, To                                string
	Changes                                 []releaseChange
	Settings, Navigation, Categories, Theme bool
}
type storageOverview struct {
	Releases                                                                    int
	Current, History, Reclaimable, Media, Database, BackupEstimate, BackupLimit int64
	FileLimit                                                                   int
}

// Listing reads only stored manifests. Disk inventory and digest checks are
// reserved for the explicit storage, cleanup and rollback views.
func (a *App) releaseList() (publish.Plan, error) {
	var plan publish.Plan
	current, _, err := a.Publisher.Current()
	if err != nil {
		return plan, err
	}
	kinds := map[int64]string{}
	rows, err := a.Store.DB.Query("SELECT id,kind FROM content")
	if err != nil {
		return plan, err
	}
	for rows.Next() {
		var id int64
		var kind string
		if err = rows.Scan(&id, &kind); err != nil {
			rows.Close()
			return plan, err
		}
		kinds[id] = kind
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return plan, err
	}
	rows, err = a.Store.DB.Query(`SELECT r.id,r.status,r.created,r.manifest,coalesce(p.protected,0),coalesce(p.removing,0)
 FROM releases r LEFT JOIN release_policy p ON p.id=r.id ORDER BY r.created DESC,r.id DESC`)
	if err != nil {
		return plan, err
	}
	defer rows.Close()
	previous := false
	for rows.Next() {
		var item publish.Release
		var raw string
		var m publish.Manifest
		if err = rows.Scan(&item.ID, &item.Status, &item.Created, &raw, &item.Protected, &item.Removing); err != nil {
			return plan, err
		}
		if json.Unmarshal([]byte(raw), &m) != nil || m.ID != item.ID {
			return plan, fmt.Errorf("invalid release record")
		}
		item.Files = len(m.Files) + 1
		for id := range m.Pointers {
			if kinds[id] == "post" {
				item.Posts++
			} else if kinds[id] == "page" {
				item.Pages++
			}
		}
		item.Keep = item.ID == current.ID
		if item.Status == "previous" && !previous && !item.Removing {
			item.Keep = true
			previous = true
		}
		if item.ID != current.ID {
			added, updated, removed := 0, 0, 0
			for id, rev := range m.Pointers {
				if current.Pointers[id] == 0 {
					added++
				} else if current.Pointers[id] != rev {
					updated++
				}
			}
			for id := range current.Pointers {
				if m.Pointers[id] == 0 {
					removed++
				}
			}
			item.Summary = fmt.Sprintf("Compared with current: %d added · %d updated · %d removed", added, updated, removed)
		} else {
			item.Summary = "Current public site"
		}
		plan.Releases = append(plan.Releases, item)
	}
	return plan, rows.Err()
}

func (a *App) releaseRecord(id string) (*publish.Manifest, error) {
	var raw string
	if err := a.Store.DB.QueryRow(`SELECT manifest FROM releases WHERE id=? AND status IN ('active','previous')
 AND NOT EXISTS(SELECT 1 FROM release_policy WHERE id=releases.id AND removing=1)`, id).Scan(&raw); err != nil {
		return nil, err
	}
	var m publish.Manifest
	if json.Unmarshal([]byte(raw), &m) != nil || m.ID != id || len(m.Routes) == 0 {
		return nil, fmt.Errorf("invalid release record")
	}
	return &m, nil
}

func (a *App) compareReleases(w http.ResponseWriter, r *http.Request) {
	current, _, err := a.Publisher.Current()
	if err != nil {
		fail(w, err)
		return
	}
	from := r.URL.Query().Get("from")
	if from == "" {
		from = current.ID
	}
	to := r.URL.Query().Get("to")
	before, err := a.releaseRecord(from)
	if err != nil {
		fail(w, err)
		return
	}
	after, err := a.releaseRecord(to)
	if err != nil {
		fail(w, err)
		return
	}
	rollback := r.URL.Query().Get("rollback") == "1"
	if rollback {
		if from != current.ID {
			fail(w, store.ErrConflict)
			return
		}
		// Verify the target before offering an irreversible public switch.
		if _, err = a.Publisher.ReadManifest(to, true); err != nil {
			fail(w, err)
			return
		}
	}
	diff := releaseDiff{From: from, To: to, Navigation: !reflect.DeepEqual(before.Site.Navigation, after.Site.Navigation),
		Categories: !reflect.DeepEqual(before.Categories, after.Categories), Theme: before.Site.Theme != after.Site.Theme}
	aSite, bSite := before.Site, after.Site
	aSite.Navigation = nil
	bSite.Navigation = nil
	aSite.Theme = ""
	bSite.Theme = ""
	diff.Settings = !reflect.DeepEqual(aSite, bSite)
	ids := map[int64]bool{}
	for id := range before.Pointers {
		ids[id] = true
	}
	for id := range after.Pointers {
		ids[id] = true
	}
	for id := range ids {
		old, new := before.Pointers[id], after.Pointers[id]
		if old == new {
			continue
		}
		action := "Updated"
		rev := new
		if old == 0 {
			action = "Added"
		} else if new == 0 {
			action = "Removed"
			rev = old
		}
		var kind, title, slug string
		var publicID int64
		if err = a.Store.DB.QueryRow(`SELECT c.kind,c.public_id,r.title,r.slug FROM revisions r JOIN content c ON c.id=r.content_id
   WHERE r.id=? AND c.id=?`, rev, id).Scan(&kind, &publicID, &title, &slug); err != nil {
			fail(w, err)
			return
		}
		url := fmt.Sprintf("/archives/%d", publicID)
		if kind == "page" {
			url = "/" + slug
		}
		diff.Changes = append(diff.Changes, releaseChange{kind, action, title, url})
	}
	// Stable presentation independent of map iteration.
	sort.Slice(diff.Changes, func(i, j int) bool { return diff.Changes[i].URL < diff.Changes[j].URL })
	p := basePage(r, "Release Comparison")
	p.ReleaseDiff = diff
	p.RollbackPreview = rollback
	a.show(w, "release-compare", p)
}

func (a *App) storageOverview() (storageOverview, error) {
	var v storageOverview
	plan, err := a.Publisher.Retention(1)
	if err != nil {
		return v, err
	}
	v.Releases = len(plan.Releases)
	v.Reclaimable = plan.Bytes
	for _, r := range plan.Releases {
		if r.Status == "active" {
			v.Current = r.Bytes
		} else {
			v.History += r.Bytes
		}
	}
	root := filepath.Join(a.Store.Dir, "private", "media")
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			v.Media += info.Size()
		}
		return nil
	})
	if err != nil {
		return v, err
	}
	info, err := os.Stat(filepath.Join(a.Store.Dir, "private", "ezink.db"))
	if err != nil {
		return v, err
	}
	v.Database = info.Size()
	// Uncompressed lower bound, excluding configuration and custom themes.
	v.BackupEstimate = v.Current + v.History + v.Media + v.Database
	v.BackupLimit = backup.MaxArchiveBytes
	v.FileLimit = backup.MaxFiles
	return v, nil
}

func humanBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
}

func (a *App) storageGet(w http.ResponseWriter, r *http.Request) {
	p := basePage(r, "Storage Overview")
	v, err := a.storageOverview()
	if err != nil {
		fail(w, err)
		return
	}
	p.Storage = []storageLine{
		{"Current release (logical)", humanBytes(v.Current)}, {"Historical releases (logical)", humanBytes(v.History)},
		{"Releases", fmt.Sprint(v.Releases)}, {"Eligible for cleanup (logical, keep 1)", humanBytes(v.Reclaimable)},
		{"Private media files", humanBytes(v.Media)}, {"Database file", humanBytes(v.Database)},
		{"Estimated uncompressed data", humanBytes(v.BackupEstimate)},
		{"Backup limits", humanBytes(v.BackupLimit) + " · " + fmt.Sprint(v.FileLimit) + " files"},
	}
	a.show(w, "storage", p)
}

type storageLine struct{ Label, Value string }

func versionLabel() string {
	return fmt.Sprintf("ezInk %s · Schema %d · Renderer %d", buildinfo.Version, buildinfo.Schema, buildinfo.Render)
}
