package publish

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"ezink/internal/auth"
	"ezink/internal/buildinfo"
	"ezink/internal/media"
	"ezink/internal/render"
	"ezink/internal/store"
	"golang.org/x/net/html"
)

type Publisher struct {
	snapshot        snapshotCache
	markdown        markdownCache
	previewMarkdown markdownCache
	Store           *store.Store
	Dir, BaseURL    string
	failpoint       func(string) error
}
type Manifest struct {
	RenderVersion int               `json:"render_version,omitempty"`
	ID            string            `json:"id"`
	Pointers      map[int64]int64   `json:"pointers"`
	Site          store.Site        `json:"site"`
	Categories    map[int64]string  `json:"categories"`
	Routes        map[string]string `json:"routes"`
	Files         map[string]string `json:"files"`
	PageInputs    map[string]string `json:"page_inputs,omitempty"`
}
type Change struct {
	ContentID, Revision  int64
	Revisions            map[int64]int64
	Withdraw, Site, Full bool
}

var idPattern = regexp.MustCompile("^[a-f0-9]{32}$")

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

// After a switch the public symlink can be ahead of the database. Do not
// replace that snapshot with one built from stale pointers before Recover.
func (p *Publisher) checkSwitch() error {
	id, err := p.currentID()
	if os.IsNotExist(err) {
		return nil // Initial build, or offline rebuild of a missing link.
	}
	if err != nil {
		return err
	}
	var active bool
	if err := p.Store.DB.QueryRow("SELECT EXISTS(SELECT 1 FROM releases WHERE id=? AND status='active')", id).Scan(&active); err != nil {
		return err
	}
	if !active {
		return fmt.Errorf("release switch incomplete, restart to reconcile")
	}
	return nil
}

func (p *Publisher) Build(change Change) (*Manifest, error) {
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		return nil, e
	}
	defer lock.Close()
	if e := p.checkSwitch(); e != nil {
		return nil, e
	}
	ptr, e := p.Store.Published()
	if e != nil {
		return nil, e
	}
	if change.ContentID != 0 {
		c, e := p.Store.Content(change.ContentID)
		if e != nil {
			return nil, e
		}
		if change.Withdraw {
			delete(ptr, c.ID)
		} else {
			if c.Current != change.Revision || change.Revision == 0 {
				return nil, store.ErrConflict
			}
			ptr[c.ID] = change.Revision
		}
	}
	for id, revision := range change.Revisions {
		c, err := p.Store.Content(id)
		if err != nil {
			return nil, err
		}
		if revision == 0 || c.Current != revision {
			return nil, store.ErrConflict
		}
		ptr[id] = revision
	}
	site, e := p.Store.Site(!change.Site)
	if e != nil {
		return nil, e
	}
	cats, e := p.Store.Categories()
	if e != nil {
		return nil, e
	}
	names := map[int64]string{}
	for _, c := range cats {
		n := c.PublishedName
		if change.Site {
			n = c.Name
		}
		if n != "" {
			names[c.ID] = n
		}
	}
	theme, e := render.LoadTheme(p.Dir, site.Theme)
	if e != nil {
		return nil, e
	}
	id := auth.Digest(auth.Token())[:32]
	root := filepath.Join(p.Dir, "releases")
	if e = os.MkdirAll(root, 0700); e != nil {
		return nil, e
	}
	stage := filepath.Join(root, ".stage-"+id)
	pub := filepath.Join(stage, "public")
	if e = os.MkdirAll(pub, 0755); e != nil {
		return nil, e
	}
	defer os.RemoveAll(stage)
	m := &Manifest{RenderVersion: buildinfo.Render, ID: id, Pointers: ptr, Site: site, Categories: names, Routes: map[string]string{}, Files: map[string]string{}, PageInputs: map[string]string{}}
	// A previous release is only an optional source of copy-on-write blocks.
	// A missing or invalid release must never prevent a fresh full build.
	previous, previousRoot, previousErr := p.Current()
	if previousErr != nil {
		previous, previousRoot = nil, ""
	}
	write := func(file string, data []byte) error {
		if p.failpoint != nil {
			if err := p.failpoint("write"); err != nil {
				return err
			}
		}
		if !safeFile(file) {
			return fmt.Errorf("unsafe output path")
		}
		if _, ok := m.Files[file]; ok {
			return fmt.Errorf("duplicate output %s", file)
		}
		dest := filepath.Join(pub, filepath.FromSlash(file))
		if e := os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
			return e
		}
		digest := sum(data)
		if previous == nil || previous.Files[file] != digest || !cloneSnapshotFile(previousRoot, file, dest, digest) {
			if e := writeDurable(dest, data, 0644); e != nil {
				return e
			}
		}
		m.Files[file] = digest
		return nil
	}
	route := func(url, file string, data []byte) error {
		if _, ok := m.Routes[url]; ok {
			return fmt.Errorf("duplicate route %s", url)
		}
		if e := write(file, data); e != nil {
			return e
		}
		m.Routes[url] = file
		return nil
	}
	for n, b := range theme.Assets {
		f := strings.TrimPrefix(theme.Prefix, "/") + n
		if e = route("/"+f, f, b); e != nil {
			return nil, e
		}
	}
	mediaCache := map[string]render.Image{}
	resolve := func(id string) (render.Image, error) {
		if im, ok := mediaCache[id]; ok {
			return im, nil
		}
		item, e := p.Store.Media(id)
		if e != nil {
			return render.Image{}, e
		}
		vs, e := media.Ensure(p.Store, item)
		if e != nil {
			return render.Image{}, e
		}
		var im render.Image
		var candidates []string
		for _, v := range vs {
			if v.Role != "body" {
				continue
			}
			data, e := os.ReadFile(filepath.Join(p.Dir, "private", "media", v.Storage))
			if e != nil {
				return im, e
			}
			if sum(data) != v.Digest {
				return im, fmt.Errorf("media variant digest mismatch")
			}
			f := "media/" + media.VariantName(v)
			if _, ok := m.Files[f]; !ok {
				if e = route("/"+f, f, data); e != nil {
					return im, e
				}
			}
			candidates = append(candidates, fmt.Sprintf("/%s %dw", f, v.Width))
			im.URL = "/" + f
			im.Width = v.Width
			im.Height = v.Height
		}
		if len(candidates) == 0 {
			return im, fmt.Errorf("missing body image")
		}
		im.SrcSet = strings.Join(candidates, ", ")
		im.Sizes = render.ImageSizes(im.Width)
		mediaCache[id] = im
		return im, nil
	}

	emit := func(path, file string, data []byte) error {
		if path == "" {
			return write(file, data)
		}
		return route(path, file, data)
	}
	renderer := pageRenderer{manifest: m, previous: previous, previousRoot: previousRoot, theme: theme, full: change.Full}
	var cache *markdownCache
	if !change.Full {
		cache = &p.markdown
	}
	if e = p.renderPages(m, theme, "", resolve, emit, renderer.execute, cache); e != nil {
		return nil, e
	}
	robots := "User-agent: *\nDisallow: /admin/\nSitemap: " + p.BaseURL + "/sitemap.xml\n"
	if strings.HasPrefix(p.BaseURL, "http://") {
		robots = "User-agent: *\nDisallow: /\n"
	}
	if e = route("/robots.txt", "robots.txt", []byte(robots)); e != nil {
		return nil, e
	}
	if e = writeSitemap(p.BaseURL, m.Routes, route); e != nil {
		return nil, e
	}
	if e = validateLinks(pub, m, p.BaseURL); e != nil {
		return nil, e
	}
	data, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return nil, e
	}
	if e = writeDurable(filepath.Join(stage, "manifest.json"), data, 0600); e != nil {
		return nil, e
	}
	if e = syncTreeDirs(stage); e != nil {
		return nil, e
	}
	final := filepath.Join(root, id)
	if e = os.Rename(stage, final); e != nil {
		return nil, e
	}
	if e = syncDir(root); e != nil {
		return nil, e
	}
	if e = p.Store.RecordRelease(id, "pending", string(data)); e != nil {
		return nil, e
	}
	verified, e := p.verifySnapshot(id)
	if e != nil {
		return nil, e
	}
	if p.failpoint != nil {
		if e = p.failpoint("before-switch"); e != nil {
			return nil, e
		}
	}
	if e = p.switchTo(verified); e != nil {
		if cur, _, err := p.Current(); err == nil && cur.ID == id {
			p.apply(m, string(data))
		}
		return nil, e
	}
	if p.failpoint != nil {
		if e = p.failpoint("after-switch"); e != nil {
			return nil, e
		}
	}
	if e = p.apply(m, string(data)); e != nil {
		return nil, fmt.Errorf("release switched; restart to reconcile: %w", e)
	}
	return m, nil
}
func safeFile(f string) bool {
	return f != "" && f != "." && f != ".." && path.Clean(f) == f && !strings.HasPrefix(f, "/") && !strings.HasPrefix(f, "../") && !strings.ContainsAny(f, "\\\x00")
}
func (p *Publisher) switchTo(verified *verifiedSnapshot) error {
	id := verified.manifest.ID
	if !idPattern.MatchString(id) {
		return fmt.Errorf("invalid release")
	}
	temp := filepath.Join(p.Dir, ".current-"+auth.Digest(auth.Token())[:32])
	if e := os.Symlink("releases/"+id+"/public", temp); e != nil {
		return e
	}
	defer os.Remove(temp)
	p.snapshot.files.Lock()
	defer p.snapshot.files.Unlock()
	if !p.unchanged(verified) {
		return fmt.Errorf("manifest changed before switch")
	}
	if e := os.Rename(temp, filepath.Join(p.Dir, "current")); e != nil {
		return e
	}
	p.rememberVerified(verified)
	return syncDir(p.Dir)
}
func (p *Publisher) apply(m *Manifest, data string) error {
	if e := p.Store.ApplyManifest(m.ID, data, m.Pointers, m.Site, m.Categories); e != nil {
		return e
	}
	p.snapshot.historyGeneration.Add(1)
	return nil
}
func (p *Publisher) currentID() (string, error) {
	link, e := os.Readlink(filepath.Join(p.Dir, "current"))
	if e != nil {
		return "", e
	}
	parts := strings.Split(link, "/")
	if len(parts) != 3 || parts[0] != "releases" || !idPattern.MatchString(parts[1]) || parts[2] != "public" {
		return "", fmt.Errorf("invalid current link")
	}
	return parts[1], nil
}
func (p *Publisher) ReadManifest(id string, verify bool) (*Manifest, error) {
	if !idPattern.MatchString(id) {
		return nil, fmt.Errorf("invalid release id")
	}
	root := filepath.Join(p.Dir, "releases", id)
	for _, dir := range []string{filepath.Dir(root), root, filepath.Join(root, "public")} {
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("invalid release directory")
		}
	}
	b, e := os.ReadFile(filepath.Join(root, "manifest.json"))
	if e != nil {
		return nil, e
	}
	var m Manifest
	if e = json.Unmarshal(b, &m); e != nil {
		return nil, e
	}
	if m.ID != id || len(m.Routes) == 0 || len(m.Files) == 0 {
		return nil, fmt.Errorf("manifest id mismatch")
	}
	for route, f := range m.Routes {
		if !strings.HasPrefix(route, "/") || !safeFile(f) || m.Files[f] == "" {
			return nil, fmt.Errorf("invalid manifest route")
		}
	}
	if verify {
		var record string
		if e = p.Store.DB.QueryRow("SELECT manifest FROM releases WHERE id=?", id).Scan(&record); e != nil {
			return nil, e
		}
		if record != string(b) {
			return nil, fmt.Errorf("release record mismatch: %s", id)
		}
		if e := checkTree(root, &m, false); e != nil {
			return nil, e
		}
		for f, h := range m.Files {
			if !safeFile(f) {
				return nil, fmt.Errorf("invalid manifest file")
			}
			b, e := os.ReadFile(filepath.Join(root, "public", f))
			if e != nil {
				return nil, e
			}
			if sum(b) != h {
				return nil, fmt.Errorf("release file digest mismatch: %s", f)
			}
		}
	}
	return &m, nil
}
func (p *Publisher) Recover() error {
	p.snapshot.invalidate()
	id, e := p.currentID()
	if os.IsNotExist(e) {
		if _, statErr := os.Lstat(filepath.Join(p.Dir, "current")); os.IsNotExist(statErr) {
			return nil
		}
	}
	if e != nil {
		return e
	}
	m, _, e := p.Current()
	if e != nil {
		return e
	}
	if m.ID != id {
		return fmt.Errorf("release changed during recovery")
	}
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	if e = p.apply(m, string(b)); e != nil {
		return e
	}
	return p.resumeRemoval(id)
}
func (p *Publisher) Rollback(id string) error {
	return p.RollbackFrom(id, "")
}

// RollbackFrom rejects a confirmation made against an older current release.
func (p *Publisher) RollbackFrom(id, expected string) error {
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		return e
	}
	defer lock.Close()
	if e := p.checkSwitch(); e != nil {
		return e
	}
	if expected != "" {
		current, err := p.currentID()
		if err != nil {
			return err
		}
		if current != expected {
			return store.ErrConflict
		}
	}
	verified, e := p.verifySnapshot(id)
	if e != nil {
		return e
	}
	m := verified.manifest
	var n int
	if e = p.Store.DB.QueryRow("SELECT count(*) FROM releases WHERE id=? AND status IN ('previous','active') AND NOT EXISTS(SELECT 1 FROM release_policy WHERE id=releases.id AND removing=1)", id).Scan(&n); e != nil || n != 1 {
		return fmt.Errorf("unknown release")
	}
	if e = p.switchTo(verified); e != nil {
		return e
	}
	b, e := json.MarshalIndent(m, "", "  ")
	if e != nil {
		return e
	}
	return p.apply(m, string(b))
}
func validateLinks(root string, m *Manifest, base string) error {
	for route, f := range m.Routes {
		if !strings.HasSuffix(f, ".html") {
			continue
		}
		b, e := os.ReadFile(filepath.Join(root, f))
		if e != nil {
			return e
		}
		doc, e := html.Parse(strings.NewReader(string(b)))
		if e != nil {
			return e
		}
		var walk func(*html.Node) error
		walk = func(n *html.Node) error {
			for _, a := range n.Attr {
				if a.Key == "srcset" {
					for _, candidate := range strings.Split(a.Val, ",") {
						fields := strings.Fields(candidate)
						if len(fields) != 2 || !strings.HasSuffix(fields[1], "w") {
							return fmt.Errorf("invalid srcset on %s", route)
						}
						if _, ok := m.Routes[fields[0]]; !ok {
							return fmt.Errorf("unresolved srcset %q on %s", fields[0], route)
						}
					}
					continue
				}
				if a.Key != "href" && a.Key != "src" {
					continue
				}
				u, e := url.Parse(a.Val)
				if e != nil {
					return fmt.Errorf("invalid URL on %s", route)
				}
				if u.Scheme != "" || u.Host != "" {
					if !strings.HasPrefix(a.Val, base+"/") {
						continue
					}
					u.Path = strings.TrimPrefix(u.Path, "/")
				}
				if u.Path == "" {
					continue
				}
				resolved := (&url.URL{Path: route}).ResolveReference(u).Path
				if resolved != "/" {
					resolved = strings.TrimSuffix(resolved, "/")
				}
				if _, ok := m.Routes[resolved]; !ok {
					return fmt.Errorf("unresolved link %q on %s", a.Val, route)
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				if e := walk(c); e != nil {
					return e
				}
			}
			return nil
		}
		if e = walk(doc); e != nil {
			return e
		}
	}
	return nil
}

func writeDurable(path string, data []byte, mode os.FileMode) error {
	f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if e != nil {
		return e
	}
	if _, e = f.Write(data); e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	return ce
}
func syncDir(path string) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func syncTreeDirs(root string) error {
	var dirs []string
	e := filepath.WalkDir(root, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	if e != nil {
		return e
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		if e = syncDir(dirs[i]); e != nil {
			return e
		}
	}
	return nil
}

// A nonempty target renders a single private page using the same ordering,
// pagination and theme as a release. No release files are created.
func (p *Publisher) renderPages(m *Manifest, theme *render.Theme, target string, resolve func(string) (render.Image, error), route func(string, string, []byte) error, execute func(string, string, render.View) ([]byte, error), cache *markdownCache) error {
	site, names := m.Site, m.Categories
	var e error
	kind := ""
	if target != "" {
		kind = "Theme"
	}
	asset := func(name string, data []byte) (string, error) {
		if len(data) == 0 {
			return "", nil
		}
		if target != "" {
			return "/admin/branding/" + name, nil
		}
		file := "assets/" + sum(data) + "/" + name + ".png"
		return "/" + file, route("/"+file, file, data)
	}
	logo, e := asset("logo", site.Logo)
	if e != nil {
		return e
	}
	icon, e := asset("icon", site.Icon)
	if e != nil {
		return e
	}
	var posts []render.Post
	pages := map[string]render.Post{}
	categories := map[string][]render.Post{}
	revs, e := p.Store.RevisionsForPublish(m.Pointers)
	if e != nil {
		return e
	}
	sort.Slice(revs, func(i, j int) bool {
		if revs[i].Date == revs[j].Date {
			return revs[i].PublicID > revs[j].PublicID
		}
		return revs[i].Date > revs[j].Date
	})
	for _, r := range revs {
		var body string
		if cache != nil {
			body, e = cache.render(r.Body, resolve)
		} else {
			body, e = render.MarkdownResponsive(r.Body, resolve)
		}
		if e != nil {
			return fmt.Errorf("content %d: %w", r.PublicID, e)
		}
		for i, c := range r.Categories {
			if names[c.ID] == "" {
				names[c.ID] = c.Name
			}
			r.Categories[i].Name = names[c.ID]
		}
		post := render.MakePost(site, r, body)
		if r.Kind == "page" {
			if _, ok := pages[post.URL]; ok {
				return fmt.Errorf("duplicate page %s", post.URL)
			}
			pages[post.URL] = post
		} else {
			posts = append(posts, post)
			for _, c := range post.Categories {
				categories[c.Slug] = append(categories[c.Slug], post)
			}
		}
	}
	base := func(title, desc, route string) render.View {
		return render.View{Logo: logo, Icon: icon, PreviewKind: kind, Site: render.PublicSite(site), Title: title, Description: desc, Canonical: p.BaseURL + route, Preview: kind != "" || strings.HasPrefix(p.BaseURL, "http://")}
	}
	single := func(post render.Post, older, newer *render.Post) error {
		v := base(post.Title, post.Excerpt, post.URL)
		v.Post = post
		v.Language = post.Language
		v.Older = older
		v.Newer = newer
		if post.Kind == "post" {
			v.Type = "article"
		}
		if post.Image != "" {
			v.Image = p.BaseURL + post.Image
		}
		if target != "" && target != post.URL {
			return nil
		}
		file := strings.TrimPrefix(post.URL, "/") + ".html"
		b, e := execute("single", file, v)
		if e != nil {
			return e
		}
		return route(post.URL, file, b)
	}
	for i, post := range posts {
		var older, newer *render.Post
		if i > 0 {
			newer = &posts[i-1]
		}
		if i+1 < len(posts) {
			older = &posts[i+1]
		}
		if e = single(post, older, newer); e != nil {
			return e
		}
	}
	for _, post := range pages {
		if e = single(post, nil, nil); e != nil {
			return e
		}
	}
	archive := base("Archive", "All posts from "+site.Title, "/archives")
	archive.Heading = "Archive"
	archive.Posts = posts
	archive.Total = len(posts)
	archive.Years = render.GroupYears(posts)
	archive.ExcerptOnly = true
	templateName := "archive"
	if theme.Templates.Lookup(templateName) == nil {
		templateName = "list"
	}
	if target == "" || target == "/archives" {
		b, e := execute(templateName, "archives.html", archive)
		if e != nil {
			return e
		}
		if e = route("/archives", "archives.html", b); e != nil {
			return e
		}
	}
	list := func(prefix, heading string, items []render.Post) error {
		pageSize := 10 // Category archives retain their own pagination.
		if prefix == "" {
			pageSize = site.HomePageSize()
		}
		count := (len(items) + pageSize - 1) / pageSize
		if count == 0 {
			count = 1
		}
		for i := 0; i < count; i++ {
			urlpath := prefix
			if urlpath == "" {
				urlpath = "/"
			}
			if i > 0 {
				urlpath = strings.TrimSuffix(prefix, "/") + fmt.Sprintf("/page/%d", i+1)
			}
			if target != "" && target != urlpath {
				continue
			}
			v := base(site.Title, site.Subtitle, urlpath)
			v.Heading = heading
			v.Total = len(items)
			v.Home = prefix == "" && i == 0
			v.ExcerptOnly = true
			if heading != "" {
				v.Title = heading
				v.Description = heading + " · " + site.Title
			}
			if i > 0 {
				v.Title += fmt.Sprintf(" · Page %d", i+1)
			}
			if v.Description == "" {
				v.Description = site.Title
			}
			start := i * pageSize
			end := start + pageSize
			if end > len(items) {
				end = len(items)
			}
			v.Posts = items[start:end]
			if i > 0 {
				v.Prev = prefix
				if v.Prev == "" {
					v.Prev = "/"
				}
				if i > 1 {
					v.Prev = strings.TrimSuffix(prefix, "/") + fmt.Sprintf("/page/%d", i)
				}
			}
			if i+1 < count {
				v.Next = strings.TrimSuffix(prefix, "/") + fmt.Sprintf("/page/%d", i+2)
			}
			file := strings.TrimPrefix(urlpath, "/") + ".html"
			if urlpath == "/" {
				file = "index.html"
			}
			b, e := execute("list", file, v)
			if e != nil {
				return e
			}
			if e = route(urlpath, file, b); e != nil {
				return e
			}
		}
		return nil
	}
	if e = list("", "", posts); e != nil {
		return e
	}
	for slug, items := range categories {
		heading := slug
		if len(items) > 0 {
			for _, c := range items[0].Categories {
				if c.Slug == slug {
					heading = c.Name
				}
			}
		}
		if e = list("/archives/category/"+slug, heading, items); e != nil {
			return e
		}
	}

	if target == "" || target == "/feed" {
		if e = writeFeeds(p.BaseURL, site, posts, route); e != nil {
			return e
		}
	}
	v := base("Page not found", "", "")
	v.Canonical = ""
	b, e := execute("notfound", "404.html", v)
	if e != nil {
		return e
	}
	if e = route("", "404.html", b); e != nil {
		return e
	}

	return nil
}

func (p *Publisher) Preview(target string, resolve func(string) (render.Image, error)) ([]byte, error) {
	site, err := p.Store.Site(false)
	if err != nil {
		return nil, err
	}
	ptr, err := p.Store.Published()
	if err != nil {
		return nil, err
	}
	theme, err := render.LoadTheme(p.Dir, site.Theme)
	if err != nil {
		return nil, err
	}
	theme.CSS = strings.Replace(theme.CSS, theme.Prefix, "/admin/theme-asset/"+site.Theme+"/", 1)
	theme.Prefix = "/admin/theme-asset/" + site.Theme + "/"
	m := &Manifest{Site: site, Pointers: ptr, Categories: map[int64]string{}}
	var out []byte
	err = p.renderPages(m, theme, target, resolve, func(path, file string, data []byte) error {
		if path == target || out == nil {
			out = data
		}
		return nil
	}, func(name, file string, v render.View) ([]byte, error) { return theme.Execute(name, v) }, &p.previewMarkdown)
	return out, err
}
