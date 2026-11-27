package cli

import (
	"fmt"
	"image"
	_ "image/jpeg" // still sizes
	"os"
	"path/filepath"
	"strconv"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("frames", command{
		usage: "<film> <scene>",
		help:  "write stills a quarter second apart across one scene",
		run:   runFrames,
	})
}

const (
	stillWidth = 960  // px, every still the CLI writes
	frameStep  = 0.25 // seconds between requested stills
)

type frameItem struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
}

type framesResult struct {
	Key    filmKey     `json:"key"`
	Folder string      `json:"folder"`
	Scene  int         `json:"scene"`
	Start  float64     `json:"start"`
	End    float64     `json:"end"`
	Frames []frameItem `json:"frames"`
}

// sceneOf resolves a command's <film> <scene> arguments.
func sceneOf(c *Ctx, name string, args []string) (store.Film, *analyze.Measure, analyze.Scene, error) {
	var none analyze.Scene
	if len(args) != 2 {
		return store.Film{}, nil, none, usagef("%s takes a film and a scene number", name)
	}
	n, err := strconv.Atoi(args[1])
	if err != nil {
		return store.Film{}, nil, none, usagef("scene must be a whole number, got %q", args[1])
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return store.Film{}, nil, none, err
	}
	m, cached, err := analyze.Load(film)
	if err != nil {
		return store.Film{}, nil, none, err
	}
	if !cached {
		c.Note("measured %s into %s", film.Video, film.Dir)
	}
	scenes := m.Scenes()
	if n < 1 || n > len(scenes) {
		return store.Film{}, nil, none, fmt.Errorf("scene %d is out of range: %s has %s, so the scene must be %s",
			n, film.Title, plural(len(scenes), "scene"), rangeText(len(scenes)))
	}
	return film, m, scenes[n-1], nil
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func rangeText(n int) string {
	if n == 1 {
		return "1"
	}
	return fmt.Sprintf("1 to %d", n)
}

// frameTimes are start, start+step, … before end, rounded to milliseconds.
func frameTimes(start, end float64) []float64 {
	var ts []float64
	for k := 0; ; k++ {
		t := round(start+float64(k)*frameStep, 3)
		if t >= end-0.0005 {
			break
		}
		ts = append(ts, t)
	}
	return ts
}

func runFrames(c *Ctx, args []string) (any, error) {
	film, m, sc, err := sceneOf(c, "frames", args)
	if err != nil {
		return nil, err
	}
	res := framesResult{
		Key: filmKey{Kind: film.Kind, ID: film.ID}, Folder: film.Dir,
		Scene: sc.Index, Start: round(sc.Start, 3), End: round(sc.End, 3), Frames: []frameItem{},
	}
	dir := filepath.Join("frames", fmt.Sprintf("scene-%d", sc.Index))
	if err := os.MkdirAll(film.Path(dir), 0o755); err != nil {
		return nil, err
	}
	last := float64(m.Frames-1) / m.FPS // a still past the last frame would be empty
	var seen []store.SeenFrame
	made, reused := 0, 0
	for _, t := range frameTimes(sc.Start, sc.End) {
		fr, ok, err := film.RequestedFrame(t)
		if err != nil {
			return nil, err
		}
		if ok {
			reused++
		} else {
			fr = store.SeenFrame{Seconds: t, Path: filepath.ToSlash(filepath.Join(dir, fmt.Sprintf("%08.3f.jpg", t)))}
			// Through a temporary file: another `frames` on this scene may
			// be reading the same still.
			err := store.WriteVia(film.Path(filepath.FromSlash(fr.Path)), func(tmp string) error {
				return ff.Still(film.Video, min(t, last), stillWidth, tmp)
			})
			if err != nil {
				return nil, err
			}
			made++
		}
		dst := film.Path(filepath.FromSlash(fr.Path))
		w, h, err := jpegSize(dst)
		if err != nil {
			return nil, fmt.Errorf("still at %.3f s: %w", t, err)
		}
		seen = append(seen, fr)
		res.Frames = append(res.Frames, frameItem{Seconds: t, Path: dst, Width: w, Height: h})
	}
	if err := film.AddRequestedFrames(seen); err != nil {
		return nil, err
	}
	c.Note("scene %d: %d stills written, %d reused, recorded as seen in %s", sc.Index, made, reused, film.Path("requested.json"))
	return res, nil
}

func jpegSize(path string) (int, int, error) {
	fh, err := store.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer fh.Close()
	cfg, _, err := image.DecodeConfig(fh)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}
