package cli

import (
	"math"
	"path/filepath"
	"strings"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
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
	// Transition is how the scene comes in; null for the first scene.
	Transition *transition `json:"transition"`
	// Camera is the camera's measured motion over the scene, end to end
	// (see analyze.Camera).
	Camera []analyze.CameraMove `json:"camera"`
	Stills []still              `json:"stills"`
	Beats  []any                `json:"beats"`
}

// transition is how a scene comes in: kind is one of analyze's Kind*
// values (cut, dissolve, crossfade, whip, push, pull, slide, scale, or change when
// no kind is well supported); from is where the change begins, to where the
// new picture has settled (the scene's start); confidence (0..1) is how
// well the measurements support the kind and evidence says what they show.
type transition struct {
	Kind       string  `json:"kind"`
	From       float64 `json:"from"`
	To         float64 `json:"to"`
	Confidence float64 `json:"confidence"`
	Evidence   string  `json:"evidence"`
	// Still is the time of the frame the evidence names (the plain ground of
	// a dissolve, the peak blur of a whip, the blend of a crossfade, else the
	// middle of the change), 0 for a cut (null in the JSON).
	Still float64 `json:"still"`
}

func transitionOf(s analyze.Scene) *transition {
	if s.Kind == "" {
		return nil
	}
	return &transition{Kind: s.Kind, From: round(s.From, 3), To: round(s.To, 3), Confidence: round(s.Confidence, 2), Evidence: s.Evidence, Still: s.Still}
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
	// A prepared film's scenes list their sampled frames.
	rec, ok, err := bd.ReadSampled(film)
	if err != nil {
		return nil, err
	}
	var frames []bd.Frame
	if ok && rec.StillsThere(film) {
		frames = absFrames(film, rec.Frames)
	}
	res.Scenes = sceneItems(m, m.Scenes(), frames)
	for i := range res.Scenes {
		if checked != nil {
			for _, b := range checked.BeatsOver(res.Scenes[i].Start, res.Scenes[i].End) {
				res.Scenes[i].Beats = append(res.Scenes[i].Beats, b)
			}
		}
	}
	res.SceneCount = len(res.Scenes)
	// "ready" says the scenes are measured, not that a breakdown is: say
	// why the scenes list no stills or beats yet, and what gives them.
	var none []string
	if len(frames) == 0 {
		none = append(none, "no stills (the film isn't sampled yet)")
	}
	if checked == nil {
		none = append(none, "no beats (it has no checked breakdown yet)")
	}
	if len(none) > 0 {
		c.Note("the scenes list %s: state \"ready\" means the scenes are measured; run retake-video breakdown %s for those",
			strings.Join(none, " and "), args[0])
	}
	return res, nil
}

// sceneItems lists scenes as posts.design does, each with the frames that
// fall in it as its stills, and the camera's motion over it.
func sceneItems(m *analyze.Measure, scenes []analyze.Scene, frames []bd.Frame) []sceneItem {
	items := []sceneItem{}
	for i, s := range scenes {
		item := sceneItem{
			Index: s.Index, Start: round(s.Start, 3), End: round(s.End, 3), Seconds: round(s.End-s.Start, 2),
			OpensWith: s.OpensWith, Transition: transitionOf(s), Camera: m.Camera(scenes, i), Stills: []still{}, Beats: []any{},
		}
		for _, fr := range frames {
			if fr.Seconds >= item.Start-0.0005 && fr.Seconds < item.End-0.0005 {
				item.Stills = append(item.Stills, still{Time: fr.Seconds, URL: fr.Path})
			}
		}
		items = append(items, item)
	}
	return items
}

// absFrames gives frames recorded relative to the film folder absolute
// paths.
func absFrames(film store.Film, seen []store.SeenFrame) []bd.Frame {
	out := make([]bd.Frame, len(seen))
	for i, fr := range seen {
		out[i] = bd.Frame{Seconds: fr.Seconds, Path: film.Path(filepath.FromSlash(fr.Path))}
	}
	return out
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
