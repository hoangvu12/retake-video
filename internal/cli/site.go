package cli

import (
	"github.com/hoangvu12/retake-video/internal/creds"
	"github.com/hoangvu12/retake-video/internal/pd"
	"github.com/hoangvu12/retake-video/internal/store"
)

// site is what the posts.design commands work with: the config, a client
// for the configured address (signed out) and the login store.
type site struct {
	cfg    store.Config
	client *pd.Client
	login  creds.Store
}

// openSite reads the config and opens the posts.design client and the login
// store it names.
func openSite() (site, error) {
	cfg, err := store.LoadConfig()
	if err != nil {
		return site{}, err
	}
	client, err := store.Posts(cfg)
	if err != nil {
		return site{}, err
	}
	login, err := loginStore()
	if err != nil {
		return site{}, err
	}
	return site{cfg: cfg, client: client, login: login}, nil
}

// loginStore is the stored posts.design login, kept beside the config.
func loginStore() (creds.Store, error) {
	dir, err := store.ConfigDir()
	if err != nil {
		return creds.Store{}, err
	}
	return creds.Open(dir), nil
}

// signedIn opens the site with its client signed in when a login is stored.
// A store that can't be read is noted and the client stays signed out.
func signedIn(c *Ctx) (*pd.Client, error) {
	s, err := openSite()
	if err != nil {
		return nil, err
	}
	cookie, _, ok, err := s.login.Load()
	if err != nil {
		c.Note("%v; continuing signed out", err)
		return s.client, nil
	}
	if ok {
		s.client.SetCookie(cookie)
	}
	return s.client, nil
}
