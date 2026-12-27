package web

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"ezink/internal/auth"
	"ezink/internal/backup"
	"ezink/internal/buildinfo"
	"ezink/internal/config"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func (a *App) backupGet(w http.ResponseWriter, r *http.Request) {
	a.show(w, "backup", basePage(r, "Backup & Restore"))
}

func (a *App) exportSite(w http.ResponseWriter, r *http.Request) {
	tmp, err := os.MkdirTemp("", "ezink-export-")
	if err != nil {
		http.Error(w, "Cannot create temporary backup directory.", 500)
		return
	}
	defer os.RemoveAll(tmp)
	name := "ezink-" + time.Now().UTC().Format("20060102-150405") + ".tar.gz"
	file := filepath.Join(tmp, name)
	if err := backup.Create(a.Store, a.Publisher, file, buildinfo.Version); err != nil {
		log.Printf("site export: %v", err)
		http.Error(w, "Backup failed. Check disk space, media and release integrity in the server logs.", 500)
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeFile(w, r, file)
}

// Check the session before allowing a large upload. The authenticated
// middleware checks it again under the write lock after the upload.
func (a *App) canUploadBackup(r *http.Request) bool {
	c, err := r.Cookie("ezink_session")
	if err != nil {
		return false
	}
	a.readers.RLock()
	defer a.readers.RUnlock()
	_, err = a.Store.SessionGet(auth.Digest(c.Value))
	return err == nil
}

func (a *App) importSite(w http.ResponseWriter, r *http.Request) {
	if r.PostForm.Get("confirm") != "replace" {
		http.Error(w, "Confirm replacement of the current site.", 400)
		return
	}
	file, _, err := r.FormFile("archive")
	if err != nil {
		http.Error(w, "Select an ezInk backup.", 400)
		return
	}
	defer file.Close()
	stage, err := os.MkdirTemp(a.Store.Dir, "restore-")
	if err != nil {
		http.Error(w, "Cannot create restore directory.", 500)
		return
	}
	defer os.RemoveAll(stage)
	next := filepath.Join(stage, "new")
	if err = backup.RestoreReader(file, next); err == nil {
		err = a.prepareSite(next)
	}
	if err != nil {
		log.Printf("site restore: %v", err)
		http.Error(w, "Cannot verify or rebuild this backup. The current site is unchanged. Check the archive and server logs.", 400)
		return
	}
	// Other POSTs are already serialized by authenticated. Let GETs continue
	// during validation and drain them only for the filesystem switch.
	a.readers.Lock()
	defer a.readers.Unlock()
	if err = a.Store.InstallRestore(stage); err != nil {
		log.Printf("site switch: %v", err)
		http.Error(w, "Site switch failed. Check the server logs before retrying.", 500)
		return
	}
	a.Publisher = &publish.Publisher{Store: a.Store, Dir: a.Store.Dir, BaseURL: a.Config.BaseURL}
	a.cookie(w, "ezink_session", "", "/admin", -1)
	http.Redirect(w, r, "/admin/login?restored=1", http.StatusSeeOther)
}

func (a *App) prepareSite(dir string) error {
	for _, path := range []string{"themes", "private/media"} {
		if err := os.MkdirAll(filepath.Join(dir, path), 0700); err != nil {
			return err
		}
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	s, err := store.Open(dir)
	if err != nil {
		return err
	}
	if _, _, err = s.User(); err == nil && cfg.BaseURL != a.Config.BaseURL {
		p := publish.Publisher{Store: s, Dir: dir, BaseURL: a.Config.BaseURL}
		_, err = p.Build(publish.Change{})
	}
	closeErr := s.Close()
	if err != nil {
		return err
	}
	return closeErr
}
