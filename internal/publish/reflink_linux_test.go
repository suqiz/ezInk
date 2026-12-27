//go:build linux

package publish

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestSnapshotCloneIsolationAndValidation(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "source")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	original := bytes.Repeat([]byte("independent release data\n"), 1024)
	if err := os.WriteFile(filepath.Join(src, "asset"), original, 0644); err != nil {
		t.Fatal(err)
	}
	wrong := filepath.Join(dir, "wrong")
	if cloneSnapshotFile(src, "asset", wrong, sum([]byte("different"))) {
		t.Fatal("accepted a mismatched digest")
	}
	if _, err := os.Stat(wrong); !os.IsNotExist(err) {
		t.Fatal("failed clone left a destination")
	}
	if err := os.Symlink("asset", filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	if cloneSnapshotFile(src, "link", filepath.Join(dir, "link"), sum(original)) {
		t.Fatal("accepted a symlink")
	}
	dst := filepath.Join(dir, "copy")
	if !cloneSnapshotFile(src, "asset", dst, sum(original)) {
		t.Skip("filesystem does not support reflink")
	}
	a, err := os.Stat(filepath.Join(src, "asset"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(dst)
	if err != nil {
		t.Fatal(err)
	}
	if os.SameFile(a, b) {
		t.Fatal("clone shares inode")
	}
	if err := os.WriteFile(dst, []byte("changed copy"), 0644); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(src, "asset"))
	if err != nil || !bytes.Equal(data, original) {
		t.Fatal("modifying clone changed source")
	}
	if err := os.WriteFile(filepath.Join(src, "asset"), []byte("changed source"), 0644); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(dst)
	if err != nil || string(data) != "changed copy" {
		t.Fatal("modifying source changed clone")
	}
}

func TestPublishedSnapshotsShareExtentsWhenSupported(t *testing.T) {
	filefrag, err := exec.LookPath("filefrag")
	if err != nil {
		t.Skip("filefrag unavailable")
	}
	p := fixture(t)
	old, oldRoot, err := p.Current()
	if err != nil {
		t.Fatal(err)
	}
	var asset string
	for name := range old.Files {
		if strings.HasSuffix(name, ".css") {
			asset = name
			break
		}
	}
	if asset == "" {
		t.Fatal("default theme has no CSS asset")
	}
	// Probe support using exactly the same clone path as publication.
	probe := filepath.Join(t.TempDir(), "probe")
	if !cloneSnapshotFile(oldRoot, asset, probe, old.Files[asset]) {
		t.Skip("filesystem or kernel does not support safe reflink")
	}
	next, err := p.Build(Change{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Files[asset] != old.Files[asset] {
		t.Fatal("unchanged CSS differs")
	}
	output, err := exec.Command(filefrag, "-v", filepath.Join(oldRoot, asset), filepath.Join(p.Dir, "releases", next.ID, "public", asset)).CombinedOutput()
	if err != nil {
		t.Skipf("filefrag cannot inspect filesystem: %v", err)
	}
	if strings.Count(string(output), "shared") < 2 {
		t.Fatalf("release extents are not reported shared:\n%s", output)
	}
	t.Logf("release extents:\n%s", output)
}

func TestPublishedSnapshotsRemainIndependent(t *testing.T) {
	p := fixture(t)
	old, _, err := p.Current()
	if err != nil {
		t.Fatal(err)
	}
	next, err := p.Build(Change{})
	if err != nil {
		t.Fatal(err)
	}
	oldPath := filepath.Join(p.Dir, "releases", old.ID, "public", "index.html")
	newPath := filepath.Join(p.Dir, "releases", next.ID, "public", "index.html")
	original, err := os.ReadFile(oldPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newPath, []byte("changed new snapshot"), 0644); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(oldPath)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatal("new release write changed old release")
	}
	if _, err = p.ReadManifest(old.ID, true); err != nil {
		t.Fatalf("old snapshot failed verification: %v", err)
	}
	if _, err = p.ReadManifest(next.ID, true); err == nil {
		t.Fatal("modified release passed verification")
	}
}
