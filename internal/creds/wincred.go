//go:build windows

package creds

import (
	"errors"
	"fmt"
	"syscall"
	"unsafe"
)

const haveCredentialManager = true

var (
	advapi32       = syscall.NewLazyDLL("advapi32.dll")
	procCredWriteW = advapi32.NewProc("CredWriteW")
	procCredReadW  = advapi32.NewProc("CredReadW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
	errorNotFound           = syscall.Errno(1168)
	// maxBlob is CRED_MAX_CREDENTIAL_BLOB_SIZE. A longer secret is split
	// over entries target, target#1, target#2, …
	maxBlob = 5 * 512
)

// credential is CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        syscall.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func part(base string, i int) string {
	if i == 0 {
		return base
	}
	return fmt.Sprintf("%s#%d", base, i)
}

func credWrite(base, secret string) error {
	b := []byte(secret)
	n := 0
	for len(b) > 0 || n == 0 {
		chunk := b[:min(len(b), maxBlob)]
		b = b[len(chunk):]
		if err := writeOne(part(base, n), chunk); err != nil {
			return err
		}
		n++
	}
	// Drop parts left over from a longer secret.
	for i := n; ; i++ {
		if ok, err := deleteOne(part(base, i)); err != nil || !ok {
			return err
		}
	}
}

func writeOne(name string, blob []byte) error {
	tn, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	user, _ := syscall.UTF16PtrFromString("posts.design")
	c := credential{
		Type:               credTypeGeneric,
		TargetName:         tn,
		CredentialBlobSize: uint32(len(blob)),
		Persist:            credPersistLocalMachine,
		UserName:           user,
	}
	if len(blob) > 0 {
		c.CredentialBlob = &blob[0]
	}
	if r, _, e := procCredWriteW.Call(uintptr(unsafe.Pointer(&c)), 0); r == 0 {
		return fmt.Errorf("Credential Manager refused the write: %v", e)
	}
	return nil
}

func readOne(name string) (blob []byte, ok bool, err error) {
	tn, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	var pc *credential
	if r, _, e := procCredReadW.Call(uintptr(unsafe.Pointer(tn)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&pc))); r == 0 {
		if errors.Is(e, errorNotFound) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("reading the login from Credential Manager failed: %v", e)
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(pc)))
	if pc.CredentialBlobSize > 0 {
		blob = append(blob, unsafe.Slice(pc.CredentialBlob, pc.CredentialBlobSize)...)
	}
	return blob, true, nil
}

func deleteOne(name string) (removed bool, err error) {
	tn, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return false, err
	}
	if r, _, e := procCredDelete.Call(uintptr(unsafe.Pointer(tn)), credTypeGeneric, 0); r == 0 {
		if errors.Is(e, errorNotFound) {
			return false, nil
		}
		return false, fmt.Errorf("removing the login from Credential Manager failed: %v", e)
	}
	return true, nil
}

func credRead(base string) (string, bool, error) {
	var all []byte
	for i := 0; ; i++ {
		b, ok, err := readOne(part(base, i))
		if err != nil {
			return "", false, err
		}
		if !ok {
			if i == 0 {
				return "", false, nil
			}
			return string(all), true, nil
		}
		all = append(all, b...)
	}
}

func credDelete(base string) (removed bool, err error) {
	for i := 0; ; i++ {
		ok, err := deleteOne(part(base, i))
		if err != nil {
			return removed, err
		}
		if !ok {
			return removed, nil
		}
		removed = true
	}
}
