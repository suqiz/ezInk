package main

import (
	"fmt"
	"path/filepath"

	"ezink/internal/backup"
	"ezink/internal/config"
	"ezink/internal/publish"
	"ezink/internal/store"
)

func offline(dir string, fn func(*store.Store, *publish.Publisher) error) error {
	abs, e := filepath.Abs(dir)
	if e != nil {
		return e
	}
	cfg, e := config.Load(abs)
	if e != nil {
		return e
	}
	lock, e := publish.InstanceLock(abs)
	if e != nil {
		return e
	}
	defer lock.Close()
	s, e := store.Open(abs)
	if e != nil {
		return e
	}
	defer s.Close()
	p := &publish.Publisher{Store: s, Dir: abs, BaseURL: cfg.BaseURL}
	if e = p.Recover(); e != nil {
		return e
	}
	return fn(s, p)
}
func backupCommand(args []string) error {
	f := flags("backup")
	dir := instanceFlag(f)
	out := f.String("out", "", "new backup file outside the instance")
	if e := f.Parse(args); e != nil {
		return e
	}
	if *out == "" || f.NArg() != 0 {
		return fmt.Errorf("backup requires --out NEW_FILE")
	}
	return offline(*dir, func(s *store.Store, p *publish.Publisher) error { return backup.Create(s, p, *out, version) })
}
func exportCommand(args []string) error {
	if len(args) == 0 || args[0] != "markdown" {
		return fmt.Errorf("usage: ezink export markdown --out NEW_DIRECTORY [--instance DIR]")
	}
	f := flags("export markdown")
	dir := instanceFlag(f)
	out := f.String("out", "", "new export directory outside the instance")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if *out == "" || f.NArg() != 0 {
		return fmt.Errorf("export requires --out NEW_DIRECTORY")
	}
	return offline(*dir, func(s *store.Store, p *publish.Publisher) error { return backup.ExportMarkdown(s, *out) })
}
func restoreCommand(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: ezink restore BACKUP --into NEW_DIRECTORY")
	}
	f := flags("restore")
	into := f.String("into", "", "new instance directory")
	if e := f.Parse(args[1:]); e != nil {
		return e
	}
	if *into == "" || f.NArg() != 0 {
		return fmt.Errorf("restore requires --into NEW_DIRECTORY")
	}
	return backup.Restore(args[0], *into)
}
