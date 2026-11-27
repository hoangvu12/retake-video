// Package creds keeps the posts.design login (the cookie request header) in
// Windows Credential Manager, or in a user-only file as the fallback. The
// secret never appears in an error message.
package creds

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/hoangvu12/retake-video/internal/store"
)

// Env selects the store: "file" forces the file store (tests set it, so they
// never touch the real credential store).
const Env = "RETAKE_VIDEO_CREDS"

// Store names, as reported by Where.
const (
	CredentialManager = "credential-manager"
	File              = "file"
)

// target is the Credential Manager entry name.
const target = "retake-video/posts.design-cookie"

// fileName is the fallback file in the config folder.
const fileName = "posts-design-cookie"

// Store holds one secret.
type Store struct {
	dir string // config folder, for the file store
}

// Open returns the store for the config folder dir.
func Open(dir string) Store { return Store{dir: dir} }

func (s Store) useFile() bool { return os.Getenv(Env) == File || !haveCredentialManager }

func (s Store) file() string { return filepath.Join(s.dir, fileName) }

// Save stores secret and says where: in Credential Manager when it is
// available, else (or when writing there fails) in the user-only file.
func (s Store) Save(secret string) (where string, err error) {
	if !s.useFile() {
		werr := credWrite(target, secret)
		if werr == nil {
			os.Remove(s.file()) // keep a single copy
			return CredentialManager, nil
		}
		if err := s.saveFile(secret); err != nil {
			return "", fmt.Errorf("storing the login in Credential Manager (%v) and in a file (%v) failed", werr, err)
		}
		return File, nil
	}
	if err := s.saveFile(secret); err != nil {
		return "", fmt.Errorf("storing the login in a file failed: %v", err)
	}
	return File, nil
}

func (s Store) saveFile(secret string) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	// Through a temporary file of its own (created user-only), so two logins
	// at once never share one.
	err := store.WriteVia(s.file(), func(tmp string) error { return os.WriteFile(tmp, []byte(secret), 0o600) })
	if err != nil {
		return errors.New("could not write " + s.file())
	}
	return nil
}

// Load returns the stored secret and where it was; ok is false when none is
// stored.
func (s Store) Load() (secret, where string, ok bool, err error) {
	if !s.useFile() {
		secret, ok, err := credRead(target)
		if err != nil {
			return "", "", false, err
		}
		if ok {
			return secret, CredentialManager, true, nil
		}
	}
	b, err := os.ReadFile(s.file())
	if errors.Is(err, os.ErrNotExist) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("reading the stored login in %s failed", s.file())
	}
	secret = strings.TrimSpace(string(b))
	if secret == "" {
		return "", "", false, nil
	}
	return secret, File, true, nil
}

// Delete removes the stored secret from every store it may be in; removed
// says whether there was one.
func (s Store) Delete() (removed bool, err error) {
	if !s.useFile() {
		r, err := credDelete(target)
		if err != nil {
			return false, err
		}
		removed = r
	}
	err = os.Remove(s.file())
	switch {
	case err == nil:
		removed = true
	case !errors.Is(err, os.ErrNotExist):
		return removed, fmt.Errorf("removing %s failed", s.file())
	}
	return removed, nil
}
