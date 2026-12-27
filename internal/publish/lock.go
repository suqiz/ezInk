package publish

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

type Lock struct{ f *os.File }

func Acquire(path string) (*Lock, error) {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("instance or publication is busy: %w", e)
	}
	return &Lock{f}, nil
}
func InstanceLock(dir string) (*Lock, error) { return Acquire(filepath.Join(dir, "instance.lock")) }
func (l *Lock) Close() error                 { syscall.Flock(int(l.f.Fd()), syscall.LOCK_UN); return l.f.Close() }
