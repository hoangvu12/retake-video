package cli

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("clip", command{
		usage: "<film> <scene>",
		help:  "write a silent MP4 of one scene",
		run:   runClip,
	})
}

// maxClipWidth caps a clip's width; smaller films keep their own.
const maxClipWidth = 1920

// clipStamp sits beside each clip (clips/scene-<n>.json).
type clipStamp struct {
	store.Stamp
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

type clipResult struct {
	Key     filmKey `json:"key"`
	Folder  string  `json:"folder"`
	Scene   int     `json:"scene"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

func runClip(c *Ctx, args []string) (any, error) {
	film, m, sc, err := sceneOf(c, "clip", args)
	if err != nil {
		return nil, err
	}
	start, end := round(sc.Start, 3), round(sc.End, 3)
	if err := os.MkdirAll(film.Path("clips"), 0o755); err != nil {
		return nil, err
	}
	name := filepath.Join("clips", fmt.Sprintf("scene-%d", sc.Index))
	dst := film.Path(name + ".mp4")
	stamp, err := film.StampFor(0)
	if err != nil {
		return nil, err
	}
	// The stamp says which source and range the clip was cut from.
	want := clipStamp{Stamp: stamp, Start: start, End: end}
	var have clipStamp
	ok, err := store.ReadStamped(film.Path(name+".json"), stamp, &have)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(dst)
	if ok && have == want && statErr == nil {
		c.Note("reusing %s", dst)
	} else {
		w := min(m.Info.Width, maxClipWidth) &^ 1
		err := store.WriteVia(dst, func(tmp string) error { return ff.Clip(film.Video, start, end, w, tmp) })
		if err != nil {
			return nil, err
		}
		if err := store.WriteJSON(film.Path(name+".json"), want); err != nil {
			return nil, err
		}
		c.Note("wrote %s", dst)
	}
	return clipResult{
		Key: filmKey{Kind: film.Kind, ID: film.ID}, Folder: film.Dir,
		Scene: sc.Index, Start: start, End: end, Seconds: round(end-start, 3), Path: dst,
	}, nil
}
