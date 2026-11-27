// Package store keeps retake-video's per-user config and its work folder.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/hoangvu12/retake-video/internal/pd"
)

// ConfigDirEnv overrides the folder holding the per-user config file.
const ConfigDirEnv = "RETAKE_VIDEO_CONFIG_DIR"

// PostsURLEnv overrides the posts.design base address (tests point it at a
// local fake site).
const PostsURLEnv = "RETAKE_VIDEO_POSTS_URL"

// Config is the per-user settings file.
type Config struct {
	Work string `json:"work,omitempty"`
	// PostsURL replaces https://posts.design as the site's base address.
	PostsURL string `json:"postsUrl,omitempty"`
}

// PostsURL is the posts.design base address: $RETAKE_VIDEO_POSTS_URL, else
// the config's postsUrl, else the real site.
func PostsURL(c Config) string {
	if u := os.Getenv(PostsURLEnv); u != "" {
		return u
	}
	if c.PostsURL != "" {
		return c.PostsURL
	}
	return pd.DefaultBase
}

// Posts returns a posts.design client for the configured base address.
func Posts(c Config) (*pd.Client, error) { return pd.New(PostsURL(c)) }

// ConfigDir is where the config file lives: $RETAKE_VIDEO_CONFIG_DIR, or
// retake-video under the user's config folder (%AppData% on Windows).
func ConfigDir() (string, error) {
	if d := os.Getenv(ConfigDirEnv); d != "" {
		return d, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("finding the user config folder: %w", err)
	}
	return filepath.Join(d, "retake-video"), nil
}

// ConfigFile is the path of the config file.
func ConfigFile() (string, error) {
	d, err := ConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// LoadConfig reads the config file; a missing file is an empty config.
func LoadConfig() (Config, error) {
	var c Config
	f, err := ConfigFile()
	if err != nil {
		return c, err
	}
	b, err := os.ReadFile(f)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("reading %s: %w", f, err)
	}
	return c, nil
}

// SaveConfig writes the config file, creating its folder.
func SaveConfig(c Config) error {
	f, err := ConfigFile()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(c, "", "  ")
	return os.WriteFile(f, append(b, '\n'), 0o644)
}

// WorkFolder returns the work folder and where it came from: "config" when
// set with `config work`, else "default", which is the work folder at the
// root of the git repo holding the current folder, or beside the current
// folder outside a repo.
func WorkFolder(c Config) (path, source string, err error) {
	if c.Work != "" {
		return c.Work, "config", nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", "", err
	}
	for d := wd; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return filepath.Join(d, "work"), "default", nil
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return filepath.Join(wd, "work"), "default", nil
}
