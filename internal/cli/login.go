package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"

	"github.com/hoangvu12/retake-video/internal/creds"
	"github.com/hoangvu12/retake-video/internal/pd"
	"github.com/hoangvu12/retake-video/internal/store"
)

// clipboardEnv set to "off" stops the CLI from reading the clipboard (tests
// set it).
const clipboardEnv = "RETAKE_VIDEO_CLIPBOARD"

func init() {
	register("login", command{
		usage: "--cookie [--stdin]",
		help:  "store a posts.design login: the cookie request header from the clipboard (or stdin), checked on page 2 of a search",
		run:   runLogin,
	})
	register("logout", command{
		usage: "",
		help:  "delete the stored posts.design login",
		run:   runLogout,
	})
}

type loginResult struct {
	LoggedIn bool   `json:"loggedIn"`
	Store    string `json:"store"`
	Checked  string `json:"checked"`
}

func runLogin(c *Ctx, args []string) (any, error) {
	words, o, err := parseFlags(args, nil, []string{"cookie", "stdin"})
	if err != nil {
		return nil, err
	}
	if len(words) > 0 || o["cookie"] == "" {
		return nil, usagef("login needs --cookie: copy the cookie request header of a posts.design page from your browser's DevTools, then run login --cookie")
	}
	var raw string
	if o["stdin"] != "" {
		b, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
		if err != nil {
			return nil, errors.New("reading the cookie from stdin failed")
		}
		raw = string(b)
	} else if raw, err = readClipboard(); err != nil {
		return nil, err
	}
	cookie, err := pd.CleanCookie(raw)
	if err != nil {
		return nil, err
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	client, err := store.Posts(cfg)
	if err != nil {
		return nil, err
	}
	client.SetCookie(cookie)
	if err := client.CheckLogin(); err != nil {
		if errors.Is(err, pd.ErrLoginRefused) {
			return nil, fmt.Errorf("%v, so the cookie was not stored; sign in to posts.design in your browser, copy a fresh cookie request header and run login --cookie again", err)
		}
		return nil, fmt.Errorf("checking the login failed, so the cookie was not stored: %w", err)
	}
	dir, err := store.ConfigDir()
	if err != nil {
		return nil, err
	}
	where, err := creds.Open(dir).Save(cookie)
	if err != nil {
		return nil, err
	}
	c.Note("logged in to %s; the login is stored in %s", client.Base(), where)
	return loginResult{LoggedIn: true, Store: where, Checked: client.Base()}, nil
}

type logoutResult struct {
	LoggedOut bool `json:"loggedOut"`
	Removed   bool `json:"removed"`
}

func runLogout(c *Ctx, args []string) (any, error) {
	if len(args) > 0 {
		return nil, usagef("logout takes no arguments")
	}
	dir, err := store.ConfigDir()
	if err != nil {
		return nil, err
	}
	removed, err := creds.Open(dir).Delete()
	if err != nil {
		return nil, err
	}
	if !removed {
		c.Note("no posts.design login was stored")
	}
	return logoutResult{LoggedOut: true, Removed: removed}, nil
}

// readClipboard returns the clipboard's text. Its errors never hold the text.
func readClipboard() (string, error) {
	if os.Getenv(clipboardEnv) == "off" {
		return "", fmt.Errorf("reading the clipboard is turned off (%s=off); pipe the cookie in with --stdin", clipboardEnv)
	}
	if runtime.GOOS != "windows" {
		return "", errors.New("reading the clipboard works on Windows only; pipe the cookie in with --stdin")
	}
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", "Get-Clipboard -Raw").Output()
	if err != nil {
		return "", errors.New("reading the clipboard with PowerShell failed; pipe the cookie in with --stdin instead")
	}
	return string(out), nil
}

// listClient is a posts.design client for the configured base, signed in
// when a login is stored. A store that can't be read is noted and the client
// stays signed out.
func listClient(c *Ctx, cfg store.Config) (*pd.Client, error) {
	client, err := store.Posts(cfg)
	if err != nil {
		return nil, err
	}
	dir, err := store.ConfigDir()
	if err != nil {
		return nil, err
	}
	cookie, _, ok, err := creds.Open(dir).Load()
	if err != nil {
		c.Note("%v; continuing signed out", err)
		return client, nil
	}
	if ok {
		client.SetCookie(cookie)
	}
	return client, nil
}
