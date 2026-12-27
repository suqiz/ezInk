package instance

import (
	"fmt"
	"os"
	"path/filepath"

	"ezink/internal/auth"
	"ezink/internal/config"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func Init(dir string, c config.Config, user, password string) error {
	if e := c.Validate(); e != nil {
		return e
	}
	if !auth.ValidUsername(user) {
		return fmt.Errorf("invalid username")
	}
	hash, e := auth.HashPassword(password)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(dir), 0700); e != nil {
		return e
	}
	if e = os.Mkdir(dir, 0700); e != nil && !os.IsExist(e) {
		return e
	}
	info, e := os.Lstat(dir)
	if e != nil {
		return e
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("instance must be a directory")
	}
	entries, e := os.ReadDir(dir)
	if e != nil {
		return e
	}
	if len(entries) != 0 {
		return fmt.Errorf("instance directory is not empty")
	}
	if e = os.Chmod(dir, 0700); e != nil {
		return e
	}
	lock, e := publish.InstanceLock(dir)
	if e != nil {
		return e
	}
	defer lock.Close()
	for _, d := range []string{"private", "private/media", "themes", "releases", "backups", "imports"} {
		if e = os.MkdirAll(filepath.Join(dir, d), 0700); e != nil {
			return e
		}
	}
	if e = config.Write(dir, c); e != nil {
		return e
	}
	dbFile, e := os.OpenFile(filepath.Join(dir, "private", "ezink.db"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if e != nil {
		return e
	}
	if e = dbFile.Close(); e != nil {
		return e
	}
	s, e := store.Open(dir)
	if e != nil {
		return e
	}
	defer s.Close()
	if e = s.Initialize(user, hash); e != nil {
		return e
	}
	p := publish.Publisher{Store: s, Dir: dir, BaseURL: c.BaseURL}
	_, e = p.Build(publish.Change{})
	return e
}
