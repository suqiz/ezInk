package publish

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Release struct {
	ID, Status, Created                  string
	Summary                              string
	Protected, Removing, Keep, Candidate bool
	Posts, Pages, Files                  int
	Bytes                                int64
}

type Plan struct {
	Releases []Release
	Count    int
	Bytes    int64
	Token    string
}

// Inventory is derived from the release record and actual files. Unknown
// directories, symlinks and unlisted files must never be swept up in cleanup.
func checkTree(root string, m *Manifest, partial bool) error {
	expected := map[string]bool{"manifest.json": true}
	directories := map[string]bool{".": true, "public": true}
	for name := range m.Files {
		if !safeFile(name) {
			return fmt.Errorf("invalid release file")
		}
		file := filepath.Join("public", name)
		expected[file] = true
		for dir := filepath.Dir(file); dir != "."; dir = filepath.Dir(dir) {
			directories[dir] = true
		}
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() && directories[name] {
			return nil
		}
		if !d.Type().IsRegular() || !expected[name] {
			return fmt.Errorf("unexpected entry in release %s: %s", m.ID, name)
		}
		delete(expected, name)
		return nil
	})
	if err != nil {
		return err
	}
	if !partial && len(expected) != 0 {
		return fmt.Errorf("incomplete release %s", m.ID)
	}
	return nil
}

func (p *Publisher) inventory(keep int) (Plan, error) {
	var plan Plan
	if keep < 1 || keep > 10000 {
		return plan, fmt.Errorf("retain between 1 and 10000 releases")
	}
	current, e := p.currentID()
	if e != nil {
		return plan, e
	}
	rows, e := p.Store.DB.Query(`SELECT r.id,r.status,r.created,r.manifest,coalesce(t.protected,0),coalesce(t.removing,0)
 FROM releases r LEFT JOIN release_policy t ON t.id=r.id ORDER BY r.created DESC,r.id DESC`)
	if e != nil {
		return plan, e
	}
	defer rows.Close()
	var previous, active bool
	published := 0
	var ids []string
	for rows.Next() {
		var r Release
		var raw string
		if e = rows.Scan(&r.ID, &r.Status, &r.Created, &raw, &r.Protected, &r.Removing); e != nil {
			return plan, e
		}
		var m Manifest
		if e = json.Unmarshal([]byte(raw), &m); e != nil || m.ID != r.ID || !idPattern.MatchString(r.ID) {
			return plan, fmt.Errorf("invalid release record")
		}
		if r.ID == current {
			active = r.Status == "active"
			r.Keep = true
		}
		if r.Status == "previous" && !previous && !r.Removing {
			r.Keep = true
			previous = true
		}
		r.Candidate = published >= keep && r.Status == "previous" && !r.Keep && !r.Protected && !r.Removing
		if !r.Removing && (r.Status == "active" || r.Status == "previous") {
			published++
		}
		root := filepath.Join(p.Dir, "releases", r.ID)
		for url, file := range m.Routes {
			if strings.HasPrefix(url, "/archives/") && !strings.Contains(strings.TrimPrefix(url, "/archives/"), "/") {
				r.Posts++
			}
			if strings.Count(url, "/") == 1 && url != "/" && strings.HasSuffix(file, ".html") && file != "archives.html" {
				r.Pages++
			}
		}
		r.Files = len(m.Files) + 1
		if !r.Removing {
			if e = checkTree(root, &m, false); e != nil {
				return plan, e
			}
			rawFile, e := os.ReadFile(filepath.Join(root, "manifest.json"))
			if e != nil {
				return plan, e
			}
			if string(rawFile) != raw {
				return plan, fmt.Errorf("release record mismatch: %s", r.ID)
			}
			r.Bytes = int64(len(rawFile))
			for file := range m.Files {
				st, e := os.Lstat(filepath.Join(root, "public", file))
				if e != nil {
					return plan, e
				}
				r.Bytes += st.Size()
			}
		}
		if r.Candidate {
			ids = append(ids, r.ID)
			plan.Count++
			plan.Bytes += r.Bytes
		}
		plan.Releases = append(plan.Releases, r)
	}
	if e = rows.Err(); e != nil {
		return plan, e
	}
	if !active {
		return plan, fmt.Errorf("release switch incomplete, restart to reconcile")
	}
	plan.Token = sum([]byte(fmt.Sprintf("%s/%d/%s", current, keep, strings.Join(ids, ","))))
	return plan, nil
}

func (p *Publisher) Retention(keep int) (Plan, error) {
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		return Plan{}, e
	}
	defer lock.Close()
	return p.inventory(keep)
}

func (p *Publisher) Protect(id string, protected bool) error {
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		return e
	}
	defer lock.Close()
	current, e := p.currentID()
	if e != nil {
		return e
	}
	if id == current {
		return fmt.Errorf("the active release is always protected")
	}
	res, e := p.Store.DB.Exec(`INSERT INTO release_policy(id,protected)
 SELECT id,? FROM releases WHERE id=? AND status='previous'
 ON CONFLICT(id) DO UPDATE SET protected=excluded.protected WHERE removing=0`, protected, id)
	if e != nil {
		return e
	}
	n, e := res.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return fmt.Errorf("release unavailable")
	}
	return nil
}

// Recompute the exact candidate set under the publication lock. Mark each
// deletion durably before touching its files so restart can finish the job.
func (p *Publisher) Prune(keep int, token string) error {
	lock, e := Acquire(filepath.Join(p.Dir, "publish.lock"))
	if e != nil {
		return e
	}
	defer lock.Close()
	plan, e := p.inventory(keep)
	if e != nil {
		return e
	}
	if token != plan.Token || plan.Count == 0 {
		return fmt.Errorf("release list changed. Preview cleanup again")
	}
	// Check all candidates before the first irreversible operation. The
	// removal pass also verifies each file against its record under the lock.
	for _, r := range plan.Releases {
		if r.Keep || r.Candidate {
			if _, e = p.ReadManifest(r.ID, true); e != nil {
				return e
			}
		}
	}
	for _, r := range plan.Releases {
		if !r.Candidate {
			continue
		}
		if _, e = p.Store.DB.Exec(`INSERT INTO release_policy(id,removing) VALUES(?,1)
   ON CONFLICT(id) DO UPDATE SET removing=1`, r.ID); e != nil {
			return e
		}
		if e = p.removeRelease(r.ID); e != nil {
			return e
		}
	}
	return nil
}

func (p *Publisher) resumeRemoval(current string) error {
	rows, e := p.Store.DB.Query(`SELECT r.id,r.status,t.protected FROM releases r
 JOIN release_policy t ON t.id=r.id WHERE t.removing=1`)
	if e != nil {
		return e
	}
	defer rows.Close()
	var pending []string
	for rows.Next() {
		var id, status string
		var protected bool
		if e = rows.Scan(&id, &status, &protected); e != nil {
			return e
		}
		if !idPattern.MatchString(id) || id == current || status != "previous" || protected {
			return fmt.Errorf("unsafe interrupted cleanup")
		}
		pending = append(pending, id)
	}
	if e = rows.Err(); e != nil {
		return e
	}
	rows.Close()
	for _, id := range pending {
		if e = p.removeRelease(id); e != nil {
			return e
		}
	}
	return nil
}

func (p *Publisher) removeRelease(id string) error {
	var manifest string
	if err := p.Store.DB.QueryRow(`SELECT r.manifest FROM releases r JOIN release_policy t ON t.id=r.id
 WHERE r.id=? AND r.status='previous' AND t.removing=1 AND t.protected=0`, id).Scan(&manifest); err != nil {
		return err
	}
	var m Manifest
	if err := json.Unmarshal([]byte(manifest), &m); err != nil || m.ID != id || !idPattern.MatchString(id) {
		return fmt.Errorf("invalid cleanup manifest")
	}
	root := filepath.Join(p.Dir, "releases", id)
	info, e := os.Lstat(filepath.Dir(root))
	if e != nil {
		return e
	}
	if !info.IsDir() {
		return fmt.Errorf("unsafe releases directory")
	}
	if e := checkTree(root, &m, true); e != nil && !os.IsNotExist(e) {
		return e
	}
	var paths []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			expected := m.Files[strings.TrimPrefix(rel, "public/")]
			if rel == "manifest.json" {
				expected = sum([]byte(manifest))
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil || fmt.Sprintf("%x", h.Sum(nil)) != expected {
				return fmt.Errorf("release file changed during cleanup: %s", rel)
			}
		}
		paths = append(paths, path)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Verification is read-only. Block new readers only while unlinking.
	c := &p.snapshot
	c.files.Lock()
	defer c.files.Unlock()
	c.historyGeneration.Add(1)
	for i := len(paths) - 1; i >= 0; i-- {
		if err = os.Remove(paths[i]); err != nil {
			return err
		}
		if p.failpoint != nil {
			if err = p.failpoint("remove"); err != nil {
				return err
			}
		}
	}
	if err = syncDir(filepath.Dir(root)); err != nil {
		return err
	}
	_, err = p.Store.DB.Exec("DELETE FROM releases WHERE id=?", m.ID)
	return err
}
