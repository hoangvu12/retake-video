// Cross-process safety for the film folder's files: several retake-video
// processes may run on one film at once (an agent fetching frames for
// several scenes in parallel, or preparing a film twice).
//
// Work that reads, changes and writes back files (adding to requested.json,
// sampling) holds a lock on a file beside them, <file>.lock. The lock is
// held by the operating system for the open lock file, so it ends when its
// holder lets go or dies, however it dies: there is no stale lock to take
// over, and a slow holder never loses its lock. The lock file is removed when
// the lock is let go. Every write goes through its own temporary file and a
// rename (WriteFile).

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"os"
	"time"
)

const (
	// LockWait is how long to wait for another process's lock on work that
	// takes it for moments.
	LockWait = 30 * time.Second
	// busyWait is how long a read or rename is retried while Windows
	// reports the file in use by another process.
	busyWait = 2 * time.Second
)

// Lock takes the lock on path (held through path + ".lock"), waiting up to
// wait for another process to let it go, and returns the function that lets
// it go.
func Lock(path string, wait time.Duration) (unlock func(), err error) {
	lp := path + ".lock"
	deadline := time.Now().Add(wait)
	for {
		unlock, err := tryLock(lp)
		if err != nil {
			return nil, err
		}
		if unlock != nil {
			return unlock, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s stayed locked by another retake-video process for %s", path, wait)
		}
		time.Sleep(5*time.Millisecond + rand.N(10*time.Millisecond))
	}
}

// retryBusy runs fn until it succeeds, fails with a missing file, or busyWait
// has passed. On Windows, opening or replacing a file another process has
// open fails for as long as it holds it, which is only a moment here.
func retryBusy(fn func() error) error {
	deadline := time.Now().Add(busyWait)
	for {
		err := fn()
		if err == nil || errors.Is(err, fs.ErrNotExist) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(2*time.Millisecond + rand.N(5*time.Millisecond))
	}
}

// Open opens a file in the film folder for reading, waiting a moment while
// another process is replacing it.
func Open(path string) (*os.File, error) {
	var fh *os.File
	err := retryBusy(func() (err error) {
		fh, err = os.Open(path)
		return err
	})
	return fh, err
}
