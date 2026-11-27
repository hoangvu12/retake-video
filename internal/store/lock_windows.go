//go:build windows

package store

import (
	"errors"
	"syscall"
)

const (
	fileFlagDeleteOnClose = 0x04000000 // FILE_FLAG_DELETE_ON_CLOSE
	accessDelete          = 0x00010000 // DELETE
	errSharingViolation   = syscall.Errno(32)
)

// tryLock opens lp shared with no one, so no other process can open it while
// it is held, and deleted when the handle closes, which Windows does when the
// holder lets go or dies. unlock is nil while another process holds it. A
// file left by an older retake-video is simply opened and then deleted.
func tryLock(lp string) (unlock func(), err error) {
	name, err := syscall.UTF16PtrFromString(lp)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE|accessDelete, 0, nil,
		syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL|fileFlagDeleteOnClose, 0)
	if err != nil {
		// Held by another process, or being deleted as it lets go.
		if errors.Is(err, errSharingViolation) || errors.Is(err, syscall.ERROR_ACCESS_DENIED) {
			return nil, nil
		}
		return nil, err
	}
	return func() { syscall.CloseHandle(h) }, nil
}
