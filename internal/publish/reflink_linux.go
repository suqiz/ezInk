//go:build linux

package publish

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// cloneSnapshotFile only reuses a file from a validated release, never a
// mutable source file. FICLONE gives the new file its own inode and copy-on-
// write blocks. The cloned bytes are checked before they can enter a release.
// Unsupported filesystems, corrupt sources and all clone errors fall back to
// normal generation; neither the original file nor its metadata is modified.
func cloneSnapshotFile(root, name, dest, digest string) bool {
	if root == "" || !safeFile(name) {
		return false
	}
	// Resolve every path component without following symlinks. Older kernels
	// without openat2 simply use the normal write path instead.
	absolute, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(name)))
	if err != nil {
		return false
	}
	base, err := unix.Open("/", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(base)
	fd, err := unix.Openat2(base, strings.TrimPrefix(absolute, "/"), &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return false
	}
	src := os.NewFile(uintptr(fd), absolute)
	defer src.Close()
	info, err := src.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	out, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return false
	}
	ok := false
	defer func() {
		out.Close()
		if !ok {
			os.Remove(dest)
		}
	}()
	if unix.IoctlFileClone(int(out.Fd()), int(src.Fd())) != nil {
		return false
	}
	if _, err = out.Seek(0, io.SeekStart); err != nil {
		return false
	}
	h := sha256.New()
	if _, err = io.Copy(h, out); err != nil || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return false
	}
	if err = out.Sync(); err != nil {
		return false
	}
	if err = out.Close(); err != nil {
		return false
	}
	ok = true
	return true
}
