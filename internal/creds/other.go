//go:build !windows

package creds

import "errors"

const haveCredentialManager = false

var errNoCredentialManager = errors.New("Credential Manager is Windows only")

func credWrite(string, string) error            { return errNoCredentialManager }
func credRead(string) (string, bool, error)     { return "", false, errNoCredentialManager }
func credDelete(string) (removed bool, _ error) { return false, errNoCredentialManager }
