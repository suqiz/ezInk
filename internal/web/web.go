package web

import (
	"bytes"
	"github.com/go-chi/chi/v5"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"ezink/internal/assets"
	"ezink/internal/backup"
	"ezink/internal/config"
	"ezink/internal/media"
	"ezink/internal/monitor"
	"ezink/internal/publish"
	"ezink/internal/store"
	"github.com/go-chi/chi/v5/middleware"
)

type App struct {
	Performance  monitor.History
	Store        *store.Store
	Publisher    *publish.Publisher
	Config       config.Config
	templates    *template.Template
	staticAssets map[string]programAsset
	themeCSS     programAsset
	writes       sync.Mutex
	readers      sync.RWMutex
	rateMu       sync.Mutex
	attempts     map[string]rate
}
type rate struct {
	Count int
	Until time.Time
}
type category struct {
	store.Category
	Selected bool
}

type page struct {
	Title, Message, CSRF, Action, Date, Navigation, Username, CreateKey string
	Logged, Editor                                                      bool
	SitePending                                                         bool
	Section                                                             string
	ContentKind                                                         string
	Revision                                                            store.Revision
	ContentID                                                           int64
	Items, Recent                                                       []store.Listing
	Search, Status, Sort, Previous, Next, Detail, SavedDate             string
	Selected                                                            store.Revision
	Diff                                                                []line
	Page, Keep                                                          int
	Plan                                                                publish.Plan
	Cleanup                                                             bool
	Categories                                                          []category
	History                                                             []store.Revision
	Media                                                               []store.ImageInfo
	Collections                                                         []store.Collection
	SelectedCollections                                                 map[int64]bool

	Duplicate *store.Media

	MediaFilter                  store.MediaFilter
	MediaResult                  store.MediaResult
	MediaTabs                    []mediaTab
	Months                       []string
	Back                         string
	Site                         store.Site
	ConfirmAction                string
	ConfirmValues, ConfirmTitles []string
	ReleaseDiff                  releaseDiff
	RollbackPreview              bool
	Storage                      []storageLine
	Version                      string
}

func New(s *store.Store, p *publish.Publisher, c config.Config) (*App, error) {
	b, e := assets.Files.ReadFile("admin/admin.html")
	if e != nil {
		return nil, e
	}
	files := map[string]programAsset{}
	for _, name := range []string{"ink.svg", "admin.css", "admin.js", "performance.js", "appearance.js", "editor.js", "recovery.js", "codemirror.js", "source-editor.js"} {
		file := "admin/" + name
		if name == "ink.svg" {
			file = "theme/default/ink.svg"
		}
		data, err := assets.Files.ReadFile(file)
		if err != nil {
			return nil, err
		}
		asset := newProgramAsset(data)
		url := "/admin/" + name
		fingerprinted := "/admin/static/" + asset.tag + "/" + name
		b = bytes.ReplaceAll(b, []byte(url), []byte(fingerprinted))
		files[url] = asset
		asset.immutable = true
		files[fingerprinted] = asset
	}
	css, e := assets.Files.ReadFile("theme/default/style.css")
	if e != nil {
		return nil, e
	}
	t, e := template.New("admin").Parse(string(b))
	if e != nil {
		return nil, e
	}
	return &App{Store: s, Publisher: p, Config: c, templates: t, staticAssets: files, themeCSS: newProgramAsset(css), attempts: map[string]rate{}}, nil
}
func (a *App) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.GetHead)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":"ok"}`)
	})
	r.Get("/healthz/ready", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		if _, ready := a.serviceStatus(); !ready {
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, `{"status":"unavailable"}`)
			return
		}
		io.WriteString(w, `{"status":"ready"}`)
	})
	r.Get("/admin/login", a.loginGet)
	r.Post("/admin/login", a.loginPost)
	for url := range a.staticAssets {
		r.Get(url, a.asset)
	}
	r.Group(func(r chi.Router) {
		r.Use(a.authenticated)
		r.Get("/admin/", a.dashboard)
		r.Get("/admin/performance", func(w http.ResponseWriter, r *http.Request) {
			a.show(w, "performance", basePage(r, "Performance"))
		})
		r.Get("/admin/performance/data", a.performanceData)
		r.Get("/admin/trash", a.trash)
		r.Post("/admin/trash/{id}/restore", a.untrash)
		r.Post("/admin/publish", a.batchPublish)
		r.Post("/admin/logout", a.logout)
		r.Get("/admin/content/new", a.edit)
		r.Get("/admin/content/{id}", a.edit)
		r.Post("/admin/content", a.save)
		r.Post("/admin/content/{id}", a.save)
		r.Post("/admin/content/{id}/publish", a.contentAction)
		r.Post("/admin/content/{id}/withdraw", a.contentAction)
		r.Post("/admin/content/{id}/trash", a.contentAction)
		r.Get("/admin/content/{id}/history", a.history)
		r.Post("/admin/content/{id}/restore", a.restore)
		r.Get("/admin/preview", a.preview)
		r.Post("/admin/site-preview", a.preview)
		r.Post("/admin/render", a.render)
		r.Get("/admin/categories", a.categoriesGet)
		r.Post("/admin/categories", a.categoriesPost)
		r.Get("/admin/media", a.mediaGet)
		r.Post("/admin/media", a.mediaPost)
		r.Get("/admin/media/{id}", a.mediaFile)
		r.Get("/admin/media/{id}/details", a.mediaDetails)
		r.Get("/admin/media/{id}/thumbnail", a.mediaThumbnail)
		r.Get("/admin/media/{id}/original", a.mediaOriginal)
		r.Get("/admin/media/{id}/variant/{width}", a.mediaVariant)
		r.Get("/admin/media-library", a.mediaLibrary)
		r.Post("/admin/media/{id}/delete", a.mediaDelete)
		r.Post("/admin/media/{id}/metadata", a.mediaMetadataPost)
		r.Post("/admin/media/{id}/collections", a.mediaCollectionsPost)
		r.Post("/admin/media/collections", a.mediaBatchCollections)
		r.Get("/admin/collections", a.collectionsGet)
		r.Post("/admin/collections", a.collectionsPost)
		r.Post("/admin/collections/{id}/delete", a.collectionsDelete)
		r.Get("/admin/settings", a.settingsGet)
		r.Get("/admin/account", a.accountGet)
		r.Post("/admin/account", a.accountPost)
		r.Post("/admin/settings", a.settingsPost)
		r.Post("/admin/settings/publish", a.settingsPost)
		r.Get("/admin/branding/{kind}", a.branding)
		r.Get("/admin/theme-preview", a.themePreview)
		r.Get("/admin/theme-asset/{name}/*", a.themeAsset)
		r.Get("/admin/releases", a.releasesGet)
		r.Get("/admin/releases/compare", a.compareReleases)
		r.Get("/admin/storage", a.storageGet)
		r.Get("/admin/backup", a.backupGet)
		r.Post("/admin/backup/export", a.exportSite)
		r.Post("/admin/backup/import", a.importSite)
		r.Post("/admin/releases/rollback", a.rollback)
		r.Post("/admin/releases/protect", a.protect)
		r.Post("/admin/releases/cleanup", a.cleanup)
	})
	r.Get("/admin", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/admin/", http.StatusPermanentRedirect)
	})
	// A catch-all HEAD handler would hide the more specific GET routes
	// from GetHead, including the fingerprinted editor assets.
	r.Get("/*", a.static)
	router := r
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		if a.Config.Mode == "preview" || strings.HasPrefix(r.URL.Path, "/admin") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if r.Host != a.Config.PublicHost() {
			http.Error(w, "Invalid host", http.StatusMisdirectedRequest)
			return
		}
		if strings.Contains(r.URL.Path, "\\") || strings.Contains(r.URL.Path, "\x00") || strings.Contains(r.URL.Path, "//") {
			http.Error(w, "Invalid path", 400)
			return
		}
		for _, part := range strings.Split(r.URL.Path, "/") {
			if part == "." || part == ".." {
				http.Error(w, "Invalid path", 400)
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/admin") {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method == "POST" {
			limit := int64(media.MaxBytes + (1 << 20))
			if r.URL.Path == "/admin/settings" || r.URL.Path == "/admin/settings/publish" {
				limit += media.MaxBytes
			}

			if !a.sameOrigin(r) {
				http.Error(w, "Invalid origin", http.StatusForbidden)
				return
			}
			if r.URL.Path == "/admin/backup/import" {
				if !a.canUploadBackup(r) {
					http.Error(w, "Authentication required", 401)
					return
				}
				if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
					http.Error(w, "Select a backup archive.", http.StatusBadRequest)
					return
				}
				limit = backup.MaxArchiveBytes + (256 << 20) // tar headers, manifest and multipart overhead
				_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(30 * time.Minute))
			}
			if r.URL.Path == "/admin/backup/import" || r.URL.Path == "/admin/backup/export" {
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Hour))
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			var e error
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				e = r.ParseMultipartForm(1 << 20)
			} else {
				e = r.ParseForm()
			}
			if e != nil {
				http.Error(w, "Invalid form", 400)
				return
			}
			if r.MultipartForm != nil {
				defer r.MultipartForm.RemoveAll()
			}
		}
		if r.Method != http.MethodPost {
			a.readers.RLock()
			defer a.readers.RUnlock()
		}
		router.ServeHTTP(w, r)
	})
}
func (a *App) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" {
		return origin == a.Config.BaseURL
	}
	ref, e := url.Parse(r.Header.Get("Referer"))
	return e == nil && ref.Scheme+"://"+ref.Host == a.Config.BaseURL
}
func (a *App) show(w http.ResponseWriter, name string, p page) {
	p.Section = name
	var b strings.Builder
	if e := a.templates.ExecuteTemplate(&b, name, p); e != nil {
		http.Error(w, "Template error", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	io.WriteString(w, b.String())
}
func fail(w http.ResponseWriter, e error) {
	code := http.StatusBadRequest
	if e == store.ErrConflict {
		code = http.StatusConflict
	}
	if store.IsMissing(e) {
		code = http.StatusNotFound
	}
	http.Error(w, e.Error(), code)
}
