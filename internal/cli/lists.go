package cli

import (
	"errors"
	"strings"

	"github.com/hoangvu12/retake-video/internal/pd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("search", command{
		usage: "<words> [--brand B] [--style S] [--colour C] [--tone T] [--category C] [--subject S] [--video] [--sort relevance|recent]",
		help:  "search posts.design; filters become search words",
		run:   runSearch,
	})
	register("gallery", command{
		usage: "[recent|top|launches|trends|carousels|explorations|studios|in-house|indie | category <id> | subject <id> | brand <slug>] [--colour C] [--video]",
		help:  "a posts.design gallery list, optionally in one colour",
		run:   runGallery,
	})
}

// parseFlags splits args into positional words and --name value / --name=value
// options. Names in bools take no value. Unknown names are a usage error.
func parseFlags(args []string, values, bools []string) (words []string, opts map[string]string, err error) {
	opts = map[string]string{}
	known := func(list []string, n string) bool {
		for _, k := range list {
			if k == n {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			words = append(words, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		switch {
		case known(bools, name):
			if hasVal {
				return nil, nil, usagef("--%s takes no value", name)
			}
			opts[name] = "true"
		case known(values, name):
			if !hasVal {
				if i+1 == len(args) {
					return nil, nil, usagef("--%s needs a value", name)
				}
				i++
				val = args[i]
			}
			opts[name] = val
		default:
			return nil, nil, usagef("unknown option --%s", name)
		}
	}
	return words, opts, nil
}

// listResult prints the listing and notes on stderr when it is cut short.
func listResult(c *Ctx, l pd.Listing, err error) (any, error) {
	if errors.Is(err, pd.ErrBadQuery) {
		return nil, usagef("%s", strings.TrimPrefix(err.Error(), pd.ErrBadQuery.Error()+": "))
	}
	if err != nil {
		return nil, err
	}
	if l.More != "" {
		c.Note("%s", l.More)
	}
	return l, nil
}

func runSearch(c *Ctx, args []string) (any, error) {
	words, o, err := parseFlags(args,
		[]string{"brand", "style", "colour", "tone", "category", "subject", "sort"}, []string{"video"})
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
	l, err := client.Search(pd.SearchQuery{
		Words: words, Brand: o["brand"], Style: o["style"], Colour: o["colour"], Tone: o["tone"],
		Category: o["category"], Subject: o["subject"], Video: o["video"] != "", Sort: o["sort"],
	})
	return listResult(c, l, err)
}

func runGallery(c *Ctx, args []string) (any, error) {
	words, o, err := parseFlags(args, []string{"colour"}, []string{"video"})
	if err != nil {
		return nil, err
	}
	list, name := "recent", ""
	switch len(words) {
	case 0:
	case 1:
		list = words[0]
	case 2:
		list, name = words[0], words[1]
	default:
		return nil, usagef("gallery takes a list and at most one name")
	}
	path, err := pd.GalleryPath(list, name)
	if err != nil {
		return listResult(c, pd.Listing{}, err)
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	client, err := store.Posts(cfg)
	if err != nil {
		return nil, err
	}
	l, err := client.Gallery(pd.GalleryQuery{Path: path, Colour: o["colour"], Video: o["video"] != ""})
	return listResult(c, l, err)
}
