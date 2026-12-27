package publish

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

type assetRef struct{ id, digest string }

type verifiedSnapshot struct {
	manifest *Manifest
	stamp    syscall.Stat_t
}

// Reading a manifest can update its access time. Only identity and fields
// changed by replacement or modification participate in the cache key.
func sameManifestStamp(a, b syscall.Stat_t) bool {
	return a.Dev == b.Dev && a.Ino == b.Ino && a.Mode == b.Mode &&
		a.Size == b.Size && a.Mtim == b.Mtim && a.Ctim == b.Ctim
}

// Verify outside the request locks. The manifest stamp is checked on both
// sides of verification and again before switching the public pointer.
func (p *Publisher) verifySnapshot(id string) (*verifiedSnapshot, error) {
	if !idPattern.MatchString(id) {
		return nil, fmt.Errorf("invalid release id")
	}
	name := filepath.Join(p.Dir, "releases", id, "manifest.json")
	var before, after syscall.Stat_t
	if err := syscall.Lstat(name, &before); err != nil {
		return nil, err
	}
	if before.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, fmt.Errorf("invalid manifest")
	}
	m, err := p.ReadManifest(id, true)
	if err != nil {
		return nil, err
	}
	if err = syscall.Lstat(name, &after); err != nil || !sameManifestStamp(before, after) {
		return nil, fmt.Errorf("manifest changed during verification")
	}
	return &verifiedSnapshot{manifest: m, stamp: after}, nil
}

func (p *Publisher) rememberVerified(v *verifiedSnapshot) {
	c := &p.snapshot
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = v.manifest
	c.stamp = v.stamp
	c.historyGeneration.Add(1)
}

func (p *Publisher) unchanged(v *verifiedSnapshot) bool {
	var stamp syscall.Stat_t
	name := filepath.Join(p.Dir, "releases", v.manifest.ID, "manifest.json")
	return syscall.Lstat(name, &stamp) == nil && sameManifestStamp(stamp, v.stamp)
}

type snapshotCache struct {
	// A reader pins the directory only until it has an open file descriptor.
	files             sync.RWMutex
	mu                sync.Mutex
	current           *Manifest
	stamp             syscall.Stat_t
	historyMu         sync.Mutex
	history           map[string]assetRef
	historyStamp      uint64
	historyGeneration atomic.Uint64
}

func (c *snapshotCache) invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.current = nil
	c.historyGeneration.Add(1)
}

// Current returns a read-only snapshot. The symlink selects both the manifest
// and its directory. A replaced or modified manifest must be validated again.
func (p *Publisher) Current() (*Manifest, string, error) {
	c := &p.snapshot
	c.mu.Lock()
	defer c.mu.Unlock()
	id, e := p.currentID()
	if e != nil {
		return nil, "", e
	}
	root := filepath.Join(p.Dir, "releases", id)
	var stamp syscall.Stat_t
	if e = syscall.Lstat(filepath.Join(root, "manifest.json"), &stamp); e != nil {
		return nil, "", e
	}
	if stamp.Mode&syscall.S_IFMT != syscall.S_IFREG {
		return nil, "", fmt.Errorf("invalid manifest")
	}
	if c.current == nil || c.current.ID != id || !sameManifestStamp(c.stamp, stamp) {
		m, e := p.ReadManifest(id, true)
		if e != nil {
			return nil, "", e
		}
		c.current = m
		c.stamp = stamp
	}
	return c.current, filepath.Join(root, "public"), nil
}

// Build a theme-only index once per change of release inventory. Only
// previously active releases can supply an exact fingerprinted asset path.
func (p *Publisher) historical(route string) (assetRef, error) {
	c := &p.snapshot
	c.historyMu.Lock()
	defer c.historyMu.Unlock()
	generation := c.historyGeneration.Load()
	if c.history == nil || c.historyStamp != generation {
		index := map[string]assetRef{}
		rows, e := p.Store.DB.Query(`SELECT id,manifest FROM releases WHERE status IN ('previous','active')
   AND NOT EXISTS(SELECT 1 FROM release_policy WHERE id=releases.id AND removing=1) ORDER BY created DESC`)
		if e != nil {
			return assetRef{}, e
		}
		defer rows.Close()
		for rows.Next() {
			var id, record string
			if e = rows.Scan(&id, &record); e != nil {
				return assetRef{}, e
			}
			if !idPattern.MatchString(id) {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(p.Dir, "releases", id, "manifest.json"))
			if err != nil || string(raw) != record {
				continue
			}
			m, e := p.ReadManifest(id, false)
			if e != nil {
				continue
			}
			for url, file := range m.Routes {
				parts := strings.SplitN(url, "/", 4)
				if len(parts) == 4 && parts[1] == "assets" && len(parts[2]) == 64 && url == "/"+file && index[url].id == "" {
					index[url] = assetRef{id, m.Files[file]}
				}
			}
		}
		if e = rows.Err(); e != nil {
			return assetRef{}, e
		}
		c.history = index
		c.historyStamp = generation
	}
	return c.history[route], nil
}

type PublicFile struct {
	*os.File
	Name, Digest      string
	Missing, Redirect bool
}

func (p *Publisher) OpenPublic(route string) (PublicFile, error) {
	p.snapshot.files.RLock()
	m, root, e := p.Current()
	if e != nil {
		p.snapshot.files.RUnlock()
		return PublicFile{}, e
	}
	name, ok := m.Routes[route]
	digest := m.Files[name]
	if !ok && route != "/" && strings.HasSuffix(route, "/") {
		if _, exists := m.Routes[strings.TrimSuffix(route, "/")]; exists {
			p.snapshot.files.RUnlock()
			return PublicFile{Redirect: true}, nil
		}
	}
	if !ok && fingerprintPath(route) {
		// Indexing old releases can be expensive. Do it outside the file
		// lock so current requests and publication are never held behind it.
		p.snapshot.files.RUnlock()
		ref, e := p.historical(route)
		if e != nil {
			return PublicFile{}, e
		}
		p.snapshot.files.RLock()
		// The selected current release may have changed while indexing.
		m, root, e = p.Current()
		if e != nil {
			p.snapshot.files.RUnlock()
			return PublicFile{}, e
		}
		name, ok = m.Routes[route]
		digest = m.Files[name]
		if !ok && ref.id != "" {
			root = filepath.Join(p.Dir, "releases", ref.id, "public")
			name = strings.TrimPrefix(route, "/")
			digest = ref.digest
			ok = true
		}
	}
	defer p.snapshot.files.RUnlock()
	if !ok {
		name = "404.html"
	}
	f, e := os.OpenRoot(p.Dir)
	if e != nil {
		return PublicFile{}, e
	}
	defer f.Close()
	relative, e := filepath.Rel(p.Dir, root)
	if e != nil {
		return PublicFile{}, e
	}
	file, e := f.Open(filepath.Join(relative, filepath.FromSlash(name)))
	if e != nil {
		return PublicFile{}, e
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return PublicFile{}, fmt.Errorf("invalid public file")
	}
	if root != filepath.Join(p.Dir, "releases", m.ID, "public") {
		hash := sha256.New()
		if _, e = io.Copy(hash, file); e != nil || fmt.Sprintf("%x", hash.Sum(nil)) != digest {
			file.Close()
			return PublicFile{}, fmt.Errorf("invalid historical asset")
		}
		if _, e = file.Seek(0, io.SeekStart); e != nil {
			file.Close()
			return PublicFile{}, e
		}
	}
	return PublicFile{File: file, Name: name, Digest: digest, Missing: !ok}, nil
}

// Only exact SHA-256 theme paths can be served from historical releases.
func fingerprintPath(route string) bool {
	parts := strings.SplitN(route, "/", 4)
	if len(parts) != 4 || parts[1] != "assets" || len(parts[2]) != 64 || parts[3] == "" || !safeFile(parts[3]) {
		return false
	}
	for _, c := range parts[2] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
