package bd

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// CheckedFile is the checked breakdown in the film folder, written by
// validate when the draft passes.
const CheckedFile = "breakdown.json"

// Rubric names the rules a checked breakdown was written and checked to,
// after posts.design's own rubric id.
const Rubric = "video-direction-v1-r2"

// Draft is what the agent writes: the judgement parts only.
type Draft struct {
	Breakdown Breakdown `json:"breakdown"`
	Acts      []Act     `json:"acts"`
	Model     string    `json:"model"`
}

// Breakdown is the judged direction breakdown, in posts.design's keys.
type Breakdown struct {
	Summary         string    `json:"summary"`
	Structure       Structure `json:"structure"`
	Hook            Hook      `json:"hook"`
	Beats           []Beat    `json:"beats"`
	TypeTreatment   Described `json:"typeTreatment"`
	ColourAndGround Described `json:"colourAndGround"`
	EndCard         EndCard   `json:"endCard"`
	Borrow          []Borrow  `json:"borrow"`
	Uncertainty     []string  `json:"uncertainty"`
}

type Structure struct {
	Type string    `json:"type"`
	Note string    `json:"note"`
	At   []float64 `json:"at"`
}

type Hook struct {
	OnScreen   string    `json:"onScreen"`
	WhyItHolds string    `json:"whyItHolds"`
	At         []float64 `json:"at"`
}

type Beat struct {
	StartSeconds float64   `json:"startSeconds"`
	EndSeconds   float64   `json:"endSeconds"`
	Purpose      string    `json:"purpose"`
	Shot         string    `json:"shot"`
	OnScreenText *string   `json:"onScreenText"` // nil: no text on screen
	At           []float64 `json:"at"`
}

type Described struct {
	Description string    `json:"description"`
	At          []float64 `json:"at"`
}

type EndCard struct {
	Present     bool      `json:"present"`
	Description string    `json:"description"`
	At          []float64 `json:"at"`
}

type Borrow struct {
	Idea string    `json:"idea"`
	At   []float64 `json:"at"`
}

type Act struct {
	Title        string  `json:"title"`
	StartSeconds float64 `json:"startSeconds"`
	EndSeconds   float64 `json:"endSeconds"`
}

// Cited is every `at` value in the draft, in no particular order.
func (d Draft) Cited() []float64 {
	b := d.Breakdown
	out := append([]float64{}, b.Structure.At...)
	out = append(out, b.Hook.At...)
	for _, bt := range b.Beats {
		out = append(out, bt.At...)
	}
	out = append(out, b.TypeTreatment.At...)
	out = append(out, b.ColourAndGround.At...)
	out = append(out, b.EndCard.At...)
	for _, x := range b.Borrow {
		out = append(out, x.At...)
	}
	return out
}

// Key names a film the way posts.design names a gallery item.
type Key struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

// Video is the analysed file.
type Video struct {
	URL             string  `json:"url"`
	Role            string  `json:"role"`
	DurationSeconds float64 `json:"durationSeconds"`
}

// FrameImage is one cited second and its still (a local path).
type FrameImage struct {
	Seconds float64 `json:"seconds"`
	URL     string  `json:"url"`
}

// Method says how the breakdown was made.
type Method struct {
	Rubric        string `json:"rubric"`
	Model         string `json:"model"`
	SampledFrames int    `json:"sampledFrames"`
	CreatedAt     string `json:"createdAt"`
	Note          string `json:"note"`
}

// Checked is the checked breakdown: the agent's draft (Breakdown, Acts and
// Method.Model) completed with the measured parts. It is what
// `breakdown <film>` prints with state "ready".
type Checked struct {
	Key         Key          `json:"key"`
	Title       string       `json:"title"`
	URL         *string      `json:"url"`
	SourceURL   *string      `json:"sourceUrl"`
	State       string       `json:"state"` // "ready"
	Video       Video        `json:"video"`
	Breakdown   Breakdown    `json:"breakdown"`
	Acts        []Act        `json:"acts"`
	FrameImages []FrameImage `json:"frameImages"`
	SpeechState string       `json:"speechState"` // always "pending"
	Unseen      []Unseen     `json:"unseen"`
	Method      Method       `json:"method"`
	// Sound is the measured sound section (ours, not posts.design's; see
	// analyze.Sound). A film with no audio stream gets one that says so.
	Sound any `json:"sound"`
	// Palette is the measured colour palette (ours; see analyze.Palette).
	Palette any `json:"palette"`
}

// Measured is everything the CLI, not the agent, puts in a checked
// breakdown.
type Measured struct {
	Key       Key
	Title     string
	URL       *string
	SourceURL *string
	Video     Video
	// Sampled are the frames sampled at prepare time; Requested those
	// fetched later with `frames`. Both are citable; paths are absolute.
	Sampled   []Frame
	Requested []Frame
	Unseen    []Unseen
	CreatedAt time.Time
	// Sound is the measured sound section (an *analyze.Sound).
	Sound any
	// Palette is the measured colour palette (an analyze.Palette).
	Palette any
}

// Finalize completes a draft that passed Validate with the measured parts.
func Finalize(d Draft, m Measured) Checked {
	frames := append(append([]Frame{}, m.Sampled...), m.Requested...)
	seen := map[float64]bool{}
	images := []FrameImage{}
	for _, t := range d.Cited() {
		f, ok := nearest(frames, t)
		if !ok || seen[f.Seconds] {
			continue
		}
		seen[f.Seconds] = true
		images = append(images, FrameImage{Seconds: f.Seconds, URL: f.Path})
	}
	sort.Slice(images, func(i, j int) bool { return images[i].Seconds < images[j].Seconds })

	unseen := m.Unseen
	if unseen == nil {
		unseen = []Unseen{}
	}
	if d.Breakdown.Uncertainty == nil {
		d.Breakdown.Uncertainty = []string{}
	}
	note := fmt.Sprintf("Written by %s from %d frames sampled from this exact file (960 px, about one a second, at scene starts and visible changes)", d.Model, len(m.Sampled))
	if len(m.Requested) > 0 {
		note += fmt.Sprintf(" plus %d stills it fetched with `frames`", len(m.Requested))
	}
	note += "; checked by retake-video validate: every claim cites a frame that was shown, every beat's frames lie inside it, and beats and acts cover the film. " +
		"Video facts, frame images, unseen stretches, sound and palette are measured by the CLI. Speech is not transcribed."
	return Checked{
		Key: m.Key, Title: m.Title, URL: m.URL, SourceURL: m.SourceURL, State: "ready", Video: m.Video,
		Breakdown:   d.Breakdown,
		Acts:        d.Acts,
		FrameImages: images,
		SpeechState: "pending",
		Unseen:      unseen,
		Method: Method{Rubric: Rubric, Model: d.Model, SampledFrames: len(m.Sampled),
			CreatedAt: m.CreatedAt.UTC().Format(time.RFC3339), Note: note},
		Sound:   m.Sound,
		Palette: m.Palette,
	}
}

// nearest is the frame closest to t, if one is within AtTolerance. Ties go
// to the earlier frame in the list (sampled before requested).
func nearest(frames []Frame, t float64) (Frame, bool) {
	best, bd := Frame{}, math.Inf(1)
	for _, f := range frames {
		if d := math.Abs(f.Seconds - t); d < bd-1e-9 {
			best, bd = f, d
		}
	}
	return best, bd <= AtTolerance+1e-9
}

// SceneBeat is a checked beat as `scenes` lists it under each scene it
// overlaps.
type SceneBeat struct {
	Start        float64   `json:"start"`
	End          float64   `json:"end"`
	Purpose      string    `json:"purpose"`
	Shot         string    `json:"shot"`
	OnScreenText *string   `json:"onScreenText"`
	At           []float64 `json:"at"`
}

// BeatsOver returns the checked beats that overlap [start, end), in order.
func (c Checked) BeatsOver(start, end float64) []SceneBeat {
	out := []SceneBeat{}
	for _, b := range c.Breakdown.Beats {
		if b.StartSeconds < end-0.0005 && b.EndSeconds > start+0.0005 {
			out = append(out, SceneBeat{Start: b.StartSeconds, End: b.EndSeconds, Purpose: b.Purpose,
				Shot: b.Shot, OnScreenText: b.OnScreenText, At: b.At})
		}
	}
	return out
}
