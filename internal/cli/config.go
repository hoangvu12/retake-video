package cli

import (
	"path/filepath"

	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("config", command{
		usage: "[work <path>]",
		help:  "show the settings, or set the work folder",
		run:   runConfig,
	})
}

type configResult struct {
	ConfigFile string `json:"configFile"`
	Work       string `json:"work"`
	WorkSource string `json:"workSource"`
}

func runConfig(c *Ctx, args []string) (any, error) {
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	switch {
	case len(args) == 0:
	case args[0] == "work" && len(args) == 2:
		abs, err := filepath.Abs(args[1])
		if err != nil {
			return nil, err
		}
		cfg.Work = abs
		if err := store.SaveConfig(cfg); err != nil {
			return nil, err
		}
		c.Note("work folder set to %s", abs)
	case args[0] == "work":
		return nil, usagef("config work takes one path")
	default:
		return nil, usagef("unknown setting %q", args[0])
	}
	file, err := store.ConfigFile()
	if err != nil {
		return nil, err
	}
	work, src, err := store.WorkFolder(cfg)
	if err != nil {
		return nil, err
	}
	return configResult{ConfigFile: file, Work: work, WorkSource: src}, nil
}
