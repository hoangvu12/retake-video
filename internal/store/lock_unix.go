//go:build !windows

package store

import (
	"errors"
	"os"
	"syscall"
)

// tryLock takes an flock on lp, which the kernel lets go when the holder
// does or dies. The holder removes lp before letting go, so a process that
// locked a file no longer at lp lets go and tries again. unlock is nil while
// another process holds it.
func tryLock(lp string) (unlock func(), err error) {
	fh, err := os.OpenFile(lp, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(fh.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		fh.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil
		}
		return nil, err
	}
	held, err1 := fh.Stat()
	now, err2 := os.Stat(lp)
	if err1 != nil || err2 != nil || !os.SameFile(held, now) {
		fh.Close()
		return nil, nil
	}
	return func() {
		os.Remove(lp)
		fh.Close()
	}, nil
}
