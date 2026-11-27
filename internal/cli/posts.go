package cli

import (
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("get", command{
		usage: "<posts.design link or slug>",
		help:  "a post's caption, attribution, dates, source link and video links",
		run:   runGet,
	})
	register("fetch", command{
		usage: "<posts.design link or slug>",
		help:  "download a post's detail video into its film folder (once)",
		run:   runFetch,
	})
}

type fetchResult struct {
	Film       string `json:"film"`
	Folder     string `json:"folder"`
	Path       string `json:"path"`
	Downloaded bool   `json:"downloaded"`
	URL        string `json:"url"`
	SourceURL  string `json:"sourceUrl"`
}

func runFetch(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("fetch takes one posts.design link or slug")
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	client, err := store.Posts(cfg)
	if err != nil {
		return nil, err
	}
	if _, ok := client.Slug(args[0]); !ok {
		return nil, usagef("%q is not a posts.design link or slug", args[0])
	}
	f, err := store.OpenFilm(args[0])
	if err != nil {
		return nil, err
	}
	if f.Downloaded {
		c.Note("downloaded %s", f.Video)
	} else {
		c.Note("already downloaded: %s", f.Video)
	}
	return fetchResult{Film: f.ID, Folder: f.Dir, Path: f.Video, Downloaded: f.Downloaded, URL: f.URL, SourceURL: f.SourceURL}, nil
}

func runGet(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("get takes one posts.design link or slug")
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	client, err := store.Posts(cfg)
	if err != nil {
		return nil, err
	}
	slug, ok := client.Slug(args[0])
	if !ok {
		return nil, usagef("%q is not a posts.design link or slug", args[0])
	}
	p, err := client.Post(slug)
	if err != nil {
		return nil, err
	}
	return p, nil
}
