package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Keep the instance lock, deployment configuration and local backups in place.
// A pending directory marks an incomplete switch, including after a restart.
const pendingRestore = ".restore-pending"

var sitePaths = []string{"private", "themes", "releases", "current"}

func rollbackRestore(dir string) error {
	pending := filepath.Join(dir, pendingRestore)
	if info, err := os.Lstat(pending); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("invalid restore directory")
	}
	for _, part := range []string{"new", "old"} {
		if info, err := os.Lstat(filepath.Join(pending, part)); err != nil || !info.IsDir() {
			return fmt.Errorf("invalid restore directory: missing %s", part)
		}
	}
	for _, name := range sitePaths {
		old := filepath.Join(pending, "old", name)
		if _, err := os.Lstat(old); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		live := filepath.Join(dir, name)
		if err := os.Rename(live, filepath.Join(pending, "new", name)); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(old, live); err != nil {
			return err
		}
	}
	// Retire the journal before cleanup so another interruption during
	// removal cannot leave an ambiguous partial journal.
	discard, err := os.MkdirTemp(dir, "restore-discard-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(discard)
	return os.Rename(pending, filepath.Join(discard, "failed"))
}

// InstallRestore consumes a verified site in stage/new. The caller must hold
// the instance lock and exclude all readers and writers until this returns.
func (s *Store) InstallRestore(stage string) (err error) {
	dir := s.Dir
	pending := filepath.Join(dir, pendingRestore)
	for _, name := range []string{"private/media", "themes", "backups"} {
		if err = os.MkdirAll(filepath.Join(dir, name), 0700); err != nil {
			return err
		}
	}
	old := filepath.Join(stage, "old")
	if err = os.Mkdir(old, 0700); err != nil {
		return err
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "config.toml"))
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(old, "config.toml"), cfg, 0600); err != nil {
		return err
	}
	if err = os.Rename(stage, pending); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			previous, recoveryErr := Open(dir)
			if recoveryErr != nil {
				err = errors.Join(err, fmt.Errorf("restore rollback: %w", recoveryErr))
				return
			}
			s.DB = previous.DB
		}
	}()
	if err = s.Close(); err != nil {
		return err
	}
	for _, name := range sitePaths {
		live := filepath.Join(dir, name)
		if err = os.Rename(live, filepath.Join(pending, "old", name)); err != nil {
			return err
		}
		if err = os.Rename(filepath.Join(pending, "new", name), live); err != nil {
			return err
		}
	}
	next, err := openDatabase(dir)
	if err != nil {
		return err
	}
	// Moving the journal commits the switch and retains the previous instance.
	saved := filepath.Join(dir, "backups", "pre-"+filepath.Base(stage))
	if err = os.Rename(pending, saved); err != nil {
		next.Close()
		return err
	}
	s.DB = next.DB
	return nil
}
