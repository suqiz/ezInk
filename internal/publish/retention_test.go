package publish

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestLegacyThemeAndHistoricalAssets(t *testing.T) {
	p := fixture(t)
	old, _, err := p.Current()
	if err != nil {
		t.Fatal(err)
	}
	var oldCSS string
	for route := range old.Routes {
		if filepath.Ext(route) == ".css" {
			oldCSS = route
			break
		}
	}
	if oldCSS == "" {
		t.Fatal("missing default theme stylesheet")
	}
	themeDir := filepath.Join(p.Dir, "themes", "minimal")
	if err = os.MkdirAll(filepath.Dir(themeDir), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.CopyFS(themeDir, os.DirFS("../../examples/theme/minimal")); err != nil {
		t.Fatal(err)
	}
	site, err := p.Store.Site(false)
	if err != nil {
		t.Fatal(err)
	}
	site.Theme = "minimal"
	if err = p.Store.SaveSite(site); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Build(Change{Site: true}); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"/", "/archives", oldCSS} {
		file, err := p.OpenPublic(route)
		if err != nil {
			t.Fatal(route, err)
		}
		body, err := io.ReadAll(file)
		file.Close()
		if err != nil || file.Missing || sum(body) != file.Digest {
			t.Fatal("invalid public file", route, err)
		}
	}
	if err = p.Rollback(old.ID); err != nil {
		t.Fatal(err)
	}
}

func TestRetentionAndRecovery(t *testing.T) {
	p := fixture(t)
	first, _, err := p.Current()
	if err != nil {
		t.Fatal(err)
	}
	releases := []string{first.ID}
	for i := 0; i < 5; i++ {
		m, err := p.Build(Change{})
		if err != nil {
			t.Fatal(err)
		}
		releases = append(releases, m.ID)
	}
	if err := p.Protect(releases[0], true); err != nil {
		t.Fatal(err)
	}
	plan, err := p.Retention(1)
	if err != nil || plan.Count != 3 || plan.Bytes == 0 {
		t.Fatal(plan, err)
	}
	if err = p.Protect(releases[1], true); err != nil {
		t.Fatal(err)
	}
	if err = p.Prune(1, plan.Token); err == nil {
		t.Fatal("stale plan accepted")
	}
	extra := filepath.Join(p.Dir, "releases", releases[2], "unknown")
	if err = os.Symlink(filepath.Join(p.Dir, "private"), extra); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Retention(1); err == nil {
		t.Fatal("unexpected symlink accepted")
	}
	if err = os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	plan, err = p.Retention(1)
	if err != nil || plan.Count != 2 {
		t.Fatal(plan, err)
	}
	p.failpoint = func(stage string) error {
		if stage == "remove" {
			return errors.New("interrupted")
		}
		return nil
	}
	if err = p.Prune(1, plan.Token); err == nil {
		t.Fatal("missing interruption")
	}
	p.failpoint = nil
	if err = p.Recover(); err != nil {
		t.Fatal(err)
	}
	plan, err = p.Retention(1)
	if err != nil || plan.Count != 1 {
		t.Fatal(plan, err)
	}
	if err = p.Prune(1, plan.Token); err != nil {
		t.Fatal(err)
	}
	for i, id := range releases {
		_, err := p.ReadManifest(id, true)
		if i == 2 || i == 3 {
			if !os.IsNotExist(err) {
				t.Fatal("unpruned release", id, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if err = p.Rollback(releases[4]); err != nil {
		t.Fatal(err)
	}
}

func TestPendingReleaseDoesNotCountTowardsRetention(t *testing.T) {
	p := fixture(t)
	for range 3 {
		if _, err := p.Build(Change{}); err != nil {
			t.Fatal(err)
		}
	}
	interrupted := errors.New("interrupted")
	p.failpoint = func(stage string) error {
		if stage == "before-switch" {
			return interrupted
		}
		return nil
	}
	if _, err := p.Build(Change{}); !errors.Is(err, interrupted) {
		t.Fatal(err)
	}
	plan, err := p.Retention(3)
	if err != nil || plan.Count != 1 || !plan.Releases[4].Candidate {
		t.Fatal(plan, err)
	}
}

func TestCleanupValidatesAllCandidatesBeforeDeleting(t *testing.T) {
	p := fixture(t)
	for range 3 {
		if _, err := p.Build(Change{}); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := p.Retention(1)
	if err != nil || plan.Count != 2 {
		t.Fatal(plan, err)
	}
	last := plan.Releases[3].ID
	if err := os.WriteFile(filepath.Join(p.Dir, "releases", last, "public", "index.html"), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.Prune(1, plan.Token); err == nil {
		t.Fatal("cleanup accepted a damaged candidate")
	}
	if _, err := p.ReadManifest(plan.Releases[2].ID, true); err != nil {
		t.Fatal("cleanup deleted an earlier candidate before detecting damage:", err)
	}
}

func TestSnapshotSwitchesAndCorruption(t *testing.T) {
	p := fixture(t)
	first, _, e := p.Current()
	if e != nil {
		t.Fatal(e)
	}
	next, e := p.Build(Change{})
	if e != nil {
		t.Fatal(e)
	}
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for j := 0; j < 50; j++ {
				file, e := p.OpenPublic("/")
				if e != nil {
					t.Error(e)
					return
				}
				body, e := io.ReadAll(file)
				file.Close()
				if e != nil || sum(body) != file.Digest {
					t.Error("inconsistent snapshot", e)
					return
				}
			}
		}()
	}
	for _, id := range []string{first.ID, next.ID, first.ID} {
		if e = p.Rollback(id); e != nil {
			t.Fatal(e)
		}
	}
	readers.Wait()
	path := filepath.Join(p.Dir, "releases", first.ID, "manifest.json")
	if e = os.WriteFile(path, []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, e = p.Current(); e == nil {
		t.Fatal("stale manifest accepted")
	}
}

func TestVerifiedSnapshotIsReusedAndChangedManifestRejected(t *testing.T) {
	p := fixture(t)
	first, _, err := p.Current()
	if err != nil {
		t.Fatal(err)
	}
	next, err := p.Build(Change{})
	if err != nil {
		t.Fatal(err)
	}
	if p.snapshot.current == nil || p.snapshot.current.ID != next.ID {
		t.Fatal("newly verified snapshot was not installed")
	}
	verified, err := p.verifySnapshot(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(p.Dir, "releases", first.ID, "manifest.json")
	if err = os.WriteFile(name, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = p.switchTo(verified); err == nil {
		t.Fatal("changed manifest was switched")
	}
	current, _, err := p.Current()
	if err != nil || current.ID != next.ID {
		t.Fatal("current release changed", err)
	}
}
