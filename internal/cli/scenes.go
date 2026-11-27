package cli

import (
	"math"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("scenes", command{
		usage: "<film>",
		help:  "list a film's scenes (hard cuts and transitions)",
		run:   runScenes,
	})
}

// scenesMethod is the method note, after posts.design's wording.
const scenesMethod = "Measured changes (hard cuts and transitions) of this exact file, near-identical ones merged: " +
	"hard cuts are one-frame changes across most of the frame; transitions are motion bursts or strong before/after " +
	"differences, placed where the new picture settles; changes closer than 0.75 s merge and scenes under 0.5 s fold into the next."

type filmKey struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

type videoRef struct {
	URL             string  `json:"url"`
	Role            string  `json:"role"`
	DurationSeconds float64 `json:"durationSeconds"`
}

type still struct {
	Time float64 `json:"time"`
	URL  string  `json:"url"`
}

type sceneItem struct {
	Index     int     `json:"index"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	Seconds   float64 `json:"seconds"`
	OpensWith string  `json:"opensWith"`
	Stills    []still `json:"stills"`
	Beats     []any   `json:"beats"`
}

type scenesResult struct {
	Key        filmKey     `json:"key"`
	Title      string      `json:"title"`
	URL        *string     `json:"url"`
	SourceURL  *string     `json:"sourceUrl"`
	State      string      `json:"state"`
	Video      videoRef    `json:"video"`
	Folder     string      `json:"folder"`
	SceneCount int         `json:"sceneCount"`
	Scenes     []sceneItem `json:"scenes"`
	Method     string      `json:"method"`
}

func runScenes(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("scenes takes one film")
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return nil, err
	}
	m, cached, err := analyze.Load(film)
	if err != nil {
		return nil, err
	}
	if cached {
		c.Note("using cached measurements in %s", film.Dir)
	} else {
		c.Note("measured %s into %s", film.Video, film.Dir)
	}
	res := scenesResult{
		Key:       filmKey{Kind: film.Kind, ID: film.ID},
		Title:     film.Title,
		URL:       optional(film.URL),
		SourceURL: optional(film.SourceURL),
		State:     "ready",
		Video:     videoRef{URL: film.Video, Role: "analysis", DurationSeconds: round(m.Duration(), 3)},
		Folder:    film.Dir,
		Method:    scenesMethod,
	}
	checked, _, err := checkedBreakdown(film)
	if err != nil {
		return nil, err
	}
	for _, s := range m.Scenes() {
		item := sceneItem{
			Index: s.Index, Start: round(s.Start, 3), End: round(s.End, 3), Seconds: round(s.End-s.Start, 2),
			OpensWith: s.OpensWith, Stills: []still{}, Beats: []any{},
		}
		if checked != nil {
			for _, b := range checked.BeatsOver(item.Start, item.End) {
				item.Beats = append(item.Beats, b)
			}
		}
		res.Scenes = append(res.Scenes, item)
	}
	res.SceneCount = len(res.Scenes)
	return res, nil
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func round(x float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(x*p) / p
}
