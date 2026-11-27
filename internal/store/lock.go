// Cross-process safety for the film folder's files: several retake-video
// processes may run on one film at once (an agent fetching frames for
// several scenes in parallel).
//
// A file that is read, changed and written back (requested.json) is guarded
// by a lock file beside it, <file>.lock, created exclusively; a lock older
// than lockStale was left by a process that died and is taken over. Every
// write goes through its own temporary file and a rename (WriteFile).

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
	// lockWait is how long to wait for another process's lock.
	lockWait = 30 * time.Second
	// lockStale: a lock is held for milliseconds; one this old is abandoned.
	lockStale = 10 * time.Second
	// busyWait is how long a read or rename is retried while Windows
	// reports the file in use by another process.
	busyWait = 2 * time.Second
)

// lockFile takes the lock on path, waiting for another holder, and returns
// the function that releases it.
func lockFile(path string) (unlock func(), err error) {
	lp := path + ".lock"
	deadline := time.Now().Add(lockWait)
	for {
		fh, err := os.OpenFile(lp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(fh, "%d\n", os.Getpid())
			fh.Close()
			return func() { retryBusy(func() error { return ignoreMissing(os.Remove(lp)) }) }, nil
		}
		// On Windows a lock file being removed refuses access for a moment.
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return nil, err
		}
		if st, serr := os.Stat(lp); serr == nil && time.Since(st.ModTime()) > lockStale {
			os.Remove(lp) // left by a process that died
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%s is locked by another retake-video process; if none is running, remove %s", path, lp)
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

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
