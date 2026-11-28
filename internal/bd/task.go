package bd

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hoangvu12/retake-video/internal/analyze"
)

// Task is everything an agent needs to write a film's draft breakdown with
// no other context.
type Task struct {
	Title  string
	Film   string // the film argument for later commands
	Video  string // the analysed file
	Folder string
	Draft  string // where the agent writes the draft
	Width  int
	Height int
	// StillWidth and StillHeight are the size of the stills the agent opens.
	StillWidth  int
	StillHeight int
	FPS         float64
	HasAudio    bool
	Duration    float64 // measured, seconds
	Opening     string
	Scenes      []Scene
	Frames      []Frame
	Unseen      []Unseen
	// Changing are stretches between two sampled frames where things
	// arrived on screen at more than one moment (text typing on, items
	// arriving one after another).
	Changing []Changing
	// Arrivals are the measured moments text or a mark arrived on a held
	// picture.
	Arrivals []Arrival
	// Sound is the measured sound section (ticket #8). nil: not measured yet.
	Sound any
	// Palette is the measured colour palette. nil: not measured.
	Palette *analyze.Palette
	// TitleCards are the measured title cards.
	TitleCards []analyze.TitleCard
	// EndCard is the end-card candidate, nil for none.
	EndCard *EndCandidate
}

// Scene is one measured scene.
type Scene struct {
	Index     int     `json:"index"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	OpensWith string  `json:"opensWith"`
	// Transition is how the scene comes in; nil for the first scene.
	Transition *Transition `json:"transition"`
	// Camera is the camera's measured motion over the scene.
	Camera []analyze.CameraMove `json:"camera"`
}

// Transition is how a scene comes in: Kind is cut, dissolve, crossfade,
// whip, push, pull, slide, scale or change (no kind well supported); From is where
// the change begins and To where the new picture has settled (the scene's
// start); Confidence (0..1) is how well the measurements support Kind and
// Evidence what they show.
type Transition struct {
	Kind       string  `json:"kind"`
	From       float64 `json:"from"`
	To         float64 `json:"to"`
	Confidence float64 `json:"confidence"`
	Evidence   string  `json:"evidence"`
	// Still is the time of the frame the evidence names, 0 for none.
	Still float64 `json:"still"`
}

// SureKind is the least confidence at which a transition's kind is well
// supported; below it the kind is uncertain.
const SureKind = 0.6

// midStill is the sampled frame inside the transition, to cite for it: the
// one nearest the frame its evidence names, else its middle. "none" for a
// cut or when none falls inside.
func (t Task) midStill(tr Transition) string {
	best, mid := -1, (tr.From+tr.To)/2
	if tr.Still > tr.From && tr.Still < tr.To {
		mid = tr.Still
	}
	for i, f := range t.Frames {
		if f.Seconds > tr.From+1e-6 && f.Seconds < tr.To-1e-6 && (best < 0 || math.Abs(f.Seconds-mid) < math.Abs(t.Frames[best].Seconds-mid)) {
			best = i
		}
	}
	if tr.Kind == "cut" || best < 0 {
		return "none"
	}
	return secs(t.Frames[best].Seconds)
}

// Frame is one frame the agent is shown.
type Frame struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

// Unseen is a stretch over 2 s with no sampled frame and the scenes it
// overlaps.
type Unseen struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Scenes []int   `json:"scenes"`
}

// Closer is one `frames` run to look closer with before writing: the whole
// scene, or its stretch From..To when To > From, a still every Step seconds
// (0: frames' own step).
type Closer struct {
	Scene    int
	From, To float64
	Step     float64
}

// ShortFilm is the length under which every scene gets a `frames` run.
const ShortFilm = 60.0

// A changing stretch that ends within RunsInto seconds of a scene change
// (or runs on into it) may be cut off by it: typing stopped by a dissolve.
// Its last DenseSpan seconds before the change begins are fetched a still
// every DenseStep seconds (2 or 3 frames at 24 to 30 fps), so the last
// legible state is seen.
const (
	RunsInto  = 0.5
	DenseSpan = 1.5
	DenseStep = 0.09
)

// CloserLooks are the `frames` runs to make before writing, in order. A film
// under ShortFilm gets every scene whole. A longer one gets its first (the
// hook) and last (the end card) scenes whole and, in the others, each unseen
// or changing stretch cut to the scene, stretches of a scene that overlap or
// touch in one run. Any film gets a dense run (see RunsInto) before each
// scene change a changing stretch runs into, and a run of every frame
// (at fps) over the last EdgeSpan before each scene change (see edgeLooks).
func CloserLooks(duration, fps float64, scenes []Scene, unseen []Unseen, changing []Changing) []Closer {
	out := []Closer{}
	n := len(scenes)
	if n == 0 {
		return out
	}
	if duration < ShortFilm {
		for _, s := range scenes {
			out = append(out, Closer{Scene: s.Index})
		}
		return append(append(out, denseLooks(scenes, changing)...), edgeLooks(scenes, fps)...)
	}
	stretches := slices.Clone(unseen)
	for _, c := range changing {
		stretches = append(stretches, Unseen(c))
	}
	out = append(out, Closer{Scene: 1})
	for _, s := range scenes[1 : n-1] {
		for _, u := range stretches {
			from, to := max(u.From, s.Start), min(u.To, s.End)
			c := Closer{Scene: s.Index, From: from, To: to}
			if slices.Contains(u.Scenes, s.Index) && to > from && !slices.Contains(out, c) {
				out = append(out, c)
			}
		}
	}
	if n > 1 {
		out = append(out, Closer{Scene: n})
	}
	out = append(out, denseLooks(scenes, changing)...)
	out = append(out, edgeLooks(scenes, fps)...)
	slices.SortStableFunc(out, func(a, b Closer) int {
		switch {
		case a.Scene != b.Scene:
			return a.Scene - b.Scene
		case (a.Step > 0) != (b.Step > 0):
			return map[bool]int{true: 1, false: -1}[a.Step > 0]
		}
		return int(math.Copysign(1, a.From-b.From))
	})
	return mergeLooks(out)
}

// mergeLooks joins runs over stretches of one scene that overlap or touch
// (at the same step) into one; out is sorted by scene, step, then From.
func mergeLooks(out []Closer) []Closer {
	var merged []Closer
	for _, c := range out {
		if k := len(merged) - 1; k >= 0 && merged[k].Scene == c.Scene && merged[k].Step == c.Step &&
			merged[k].To > merged[k].From && c.To > c.From && c.From <= merged[k].To+0.0005 {
			merged[k].To = max(merged[k].To, c.To)
			continue
		}
		merged = append(merged, c)
	}
	return merged
}

// denseLooks are the dense runs before each scene change a changing stretch
// runs into (see RunsInto), in the scene the stretch ends in, through a
// dissolve or crossfade to its evidence still (see throughFade).
func denseLooks(scenes []Scene, changing []Changing) []Closer {
	var out []Closer
	for i, s := range scenes {
		tr := s.Transition
		if tr == nil || i == 0 {
			continue
		}
		// The change begins in the scene before (it settles at s.Start).
		prev := scenes[i-1]
		for _, c := range changing {
			if c.From >= tr.From-0.0005 || c.To < tr.From-RunsInto {
				continue
			}
			d := Closer{Scene: prev.Index, From: max(c.From, tr.From-DenseSpan, prev.Start), To: throughFade(*tr), Step: DenseStep}
			if d.To-d.From > 0.0005 && !slices.Contains(out, d) {
				out = append(out, d)
			}
		}
	}
	return out
}

// NextSteps are the steps that follow preparing, in order; closer are the
// `frames` runs to make (CloserLooks) for a film of the given length. The
// runs are listed one command a line, under the step.
// CloserCommands are the command lines of the runs closer, for film.
func CloserCommands(film string, closer []Closer) []string {
	q := quote(film)
	out := []string{}
	for _, c := range closer {
		run := fmt.Sprintf("retake-video frames %s %d", q, c.Scene)
		if c.To > c.From {
			run += fmt.Sprintf(" --from %s --to %s", secs(c.From), secs(c.To))
		}
		if c.Step > 0 {
			run += fmt.Sprintf(" --step %g", c.Step)
		}
		// Every run is read through its contact sheets: a whole scene, a
		// stretch, a dense or an every-frame run alike.
		out = append(out, run+" --sheet")
	}
	return out
}

func NextSteps(film, draft string, duration float64, closer []Closer) []string {
	q := quote(film)
	var runs strings.Builder
	for _, run := range CloserCommands(film, closer) {
		fmt.Fprintf(&runs, "\n   - `%s`", run)
	}
	which := "every scene whole: the film is under a minute"
	if duration >= ShortFilm {
		which = "each unseen or changing stretch, plus the first and last scenes whole for the hook and the end card"
	}
	if slices.ContainsFunc(closer, func(c Closer) bool { return c.Step > 0 && !edgeRun(c) }) {
		which += fmt.Sprintf("; a run with --step %g fetches a still every 2 or 3 frames over the last %g s before a scene change that cuts off a changing stretch, where its text's last legible state is", DenseStep, DenseSpan)
	}
	if slices.ContainsFunc(closer, edgeRun) {
		which += fmt.Sprintf("; a run with a one-frame --step fetches every frame of a scene's last %g s before its scene change, where short states (a mark flashing on, a ring shrinking) fall between stills: open them all, through its contact sheet", EdgeSpan)
	}
	return []string{
		"Open and look at every frame in the task file's Frames table.",
		"Before writing, look closer: run retake-video frames " + q + " --closer once. It makes all of these `frames` runs (" + which + "), writing their stills a few at a time:" + runs.String() + "\n   " +
			"It can take several minutes on a long or large film: start it in the background and wait for it to finish. Its stdout is pure JSON (progress notes go to stderr): read it directly, without python or jq; it lists each run with its contact sheets. Any one run can also be made alone with its command above. " +
			"--sheet tiles a run's stills into contact sheets (`sheets`: 25 stills a sheet, each with its seconds printed; not citable), to read many stills at a glance and open the ones you cite. " +
			"Then run retake-video frames " + q + " --index once: it lists every still you may cite (sampled or fetched, each with its seconds, scene and path) in one list, instead of reading each run's output. " +
			"Open the stills inside the unseen and changing stretches, the dense ones and those of the hook and the end card; cite a still by its seconds exactly as printed. " +
			"retake-video frames " + q + " <scene> --from <seconds> --to <seconds> fetches one stretch of a scene; for a move no still shows, retake-video clip " + q + " <scene> writes a silent MP4 (not citable). " +
			"Write any scratch file of your own (an index dump) inside the film's work folder (the folder task.md is in), never in the shared work folder above it.",
		"Measure, don't guess: every size, extent or position claim, every hex for one element and every quote of small text comes from " + lookCmd(q) + " on the still you cite (see Measuring with look), and so does one height for the largest line of each kind of text (" + kindList() + "), the first main title always.",
		"Write the draft breakdown to " + draft + ", describing only what the cited stills show: all the legible text each beat's stills show quoted in its `onScreenText`, camera moves only as the Camera section allows, every time named in a sentence shown by a cited still, every changing stretch, arrival and visible change of state in some beat, and acts at the title cards when there are two or more.",
		"Blind re-check before validating, as the Blind re-check section says: retake-video claims " + q + " writes " + claimsPath(draft) + " for a checker who sees only it and its stills; start the checker in the background and run claims --sent at once, for every list, the first claims.md too; act on every answer, then run claims --changed and give the checker only " + ChangedFile + "; repeat until the checker confirms every claim it gets, with no edit after your last `claims --sent`.",
		"retake-video validate " + q + " — fix every error it lists and run it again until it passes; act on any warnings.",
		"retake-video breakdown " + q + " then returns the checked breakdown (state: ready).",
	}
}

// lookCmd is the `look` command line for the film q (quoted).
func lookCmd(q string) string {
	return "retake-video look " + q + " <seconds> [--crop x,y,w,h] [--grid] [--ground '#rrggbb']"
}

// claimsPath is where the agent writes the claims list for the blind
// re-check: next to the draft.
func claimsPath(draft string) string {
	return filepath.Join(filepath.Dir(draft), ClaimsFile)
}

// CheckerBrief is the brief for the blind re-check's checker, word for word
// the one in skills/breakdown/SKILL.md; the claims list goes under it.
const CheckerBrief = `You are checking claims about a film against stills from it. You have not seen the film or the draft the claims
come from, and you won't: judge each claim only by the stills listed with it.

The claims are below, or in the claims.md file whose path is given below: open it. For every claim, open every still
listed under its heading and look at the image (paths are relative to the film folder named at the top; "the same
stills as above" means the previous heading's, and a heading that points to other headings' stills means theirs).
Then answer with one line per claim, in the list's order:

<number>: confirmed
<number>: contradicted - <what the still shows instead, and which still>
<number>: not visible - <which part of the claim no listed still shows>

- Confirmed means every part of the claim shows in its stills. A claim with several parts is contradicted or not
  visible when any one part is.
- Text must match letter for letter: case, punctuation and spelling, unusual spellings included.
- Sizes, extents and positions must match what the image shows; on an image with a 10 % grid, read them off the
  grid. A measured number (a % size, height or position) comes from the look crop listed with the claim: confirm
  that the crop shows that text or thing and that the number is plausible for it. Don't measure it yourself, and
  never answer not visible only because you can't measure it by eye.
- A colour must be the colour the element shows; a hex value must name that colour.
- A claim that something appears at a time must show it on that time's still, and not on any earlier still listed
  with the claim. "Between a and b s" must show it absent on the still at a and present on the still at b; "by a
  s" must show it on the still at a.
- Under a claim, "at <seconds> s:" lines list again the stills of each time it names; the claim still stands on
  every still under its heading. Under a "between a and b s" claim, whatever the verdict, end its line with what
  each end shows: "<number>: confirmed - at a: <what the still at a shows>; at b: <what the still at b shows>",
  any text in them quoted letter for letter as it stands there (half typed included).
- A still marked "full frame for crop ..." is the whole frame of a time cited by that crop: it counts as cited.
- A quote marked "(never completes)" must match the fullest state the stills its "unfinished:" line lists show,
  on the last where the text still reads; say what each shows. With no such line, it must match the fullest state
  its stills show.
- Under a "long quote:" line, compare the quote word by word against the look crops it names (newest first), and
  give every word missing, added or different.
- Where a line under a claim asks "also answer <number>: unquoted: ...", and only there (it follows a beat's last
  on-screen text, never a type, colour or end-card claim), answer one more line, "<number>: unquoted: <text>
  (<still>); ...", with every legible text the beat's stills show (headlines, labels, list items, names, counters,
  body lines) that none of that beat's on-screen claims quotes, letter for letter, or "<number>: unquoted: none". A
  beat's "Already quoted in this beat, don't check" line counts as quoted: don't check it. In a still marked
  "inside the <change> from a to b s" (a dissolve, crossfade or other scene change), where pictures blend or move,
  list text as unquoted only when it reads plainly and the beat doesn't already quote it. A still marked
  "before this beat, for dating" shows the picture before the beat starts: list no text from it. Text an entry
  under "Covered by the uncertainty section" names is accounted for: don't list it.
- Counts and mechanisms (how many, "grows into", "slides in") must be what the stills show, in the summary and the
  ideas to borrow too.
- A beat's purpose or an act's title is confirmed when its stills fit it, and contradicted when they plainly don't.
- What the stills don't settle is not visible, never confirmed.
- The "Measured, don't check" section is context from measurements, not claims: don't answer it. A scene change's
  kind and time in a claim ("a cut at 2.000 s") are confirmed when they match that section; judge the pictures on
  either side by the stills.

Open only the claims file and the stills it lists, run no commands, and change nothing. Answer only with the lines.

Claims:
`

func quote(s string) string {
	if strings.ContainsAny(s, " \t&()'") {
		return `"` + s + `"`
	}
	return s
}

func secs(x float64) string { return fmt.Sprintf("%.3f", x) }

func (t Task) sceneOf(sec float64) int {
	for _, s := range t.Scenes {
		if sec >= s.Start-1e-6 && sec < s.End-1e-6 {
			return s.Index
		}
	}
	if len(t.Scenes) > 0 {
		return t.Scenes[len(t.Scenes)-1].Index
	}
	return 0
}

// Markdown renders the task file.
func (t Task) Markdown() string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	p("# Breakdown task: %s\n\n", t.Title)
	p("Write a direction breakdown of this film in posts.design's format, from the frames listed below. ")
	p("The CLI measured everything that can be measured; you write only what needs judgement.\n\n")
	p("- Film: `%s`\n- Film folder: `%s`\n- Write your draft to: `%s`\n\n", t.Video, t.Folder, t.Draft)

	p("## Steps\n\n")
	for i, s := range NextSteps(t.Film, t.Draft, t.Duration, CloserLooks(t.Duration, t.FPS, t.Scenes, t.Unseen, t.Changing)) {
		p("%d. %s\n", i+1, s)
	}
	p("\n")

	p("## Measured facts\n\n")
	audio := "yes"
	if !t.HasAudio {
		audio = "no audio stream"
	}
	p("- Length: %s s\n- Frame: %d×%d, %s fps\n", secs(t.Duration), t.Width, t.Height, trim(t.FPS))
	if t.StillWidth > 0 {
		p("- Stills: %d×%d px, every still you open (sampled or fetched), scaled from the %d×%d source. "+
			"Type size is the text's height (cap height, or ascender to baseline on mixed case) as a share of the still's height (the same share of the source frame's), measured with `look` on the still you cite, not by eye.\n",
			t.StillWidth, t.StillHeight, t.Width, t.Height)
	}
	p("- Sound: %s\n- Scenes: %d\n- Sampled frames: %d\n\n", audio, len(t.Scenes), len(t.Frames))
	p("The summary must open with exactly this sentence, then one or two sentences of your own:\n\n")
	p("    %s\n\n", t.Opening)

	p("## Scenes\n\n")
	p("Each scene after the first comes in by the measured kind of change: cut (one frame to the next, also inside a camera move), dissolve (through a plain ground), crossfade (a double image: one picture fading into the next), whip (a move with strong motion blur), push (the picture grows: a push-in), pull (it shrinks: a pull-back), slide (it moves one way without blur), scale (part of the frame changes scale while the rest does not: a window shrinking away or growing in) or change (no kind is well supported). ")
	p("`confidence` (0 to 1) is how well the measurements support the kind and `evidence` says what they show. ")
	p("The change runs from `from` to `to`, where the new picture has settled (the scene's start). ")
	p("The mid-change still is the sampled frame nearest the moment the `evidence` names (the plain ground of a dissolve, the double image of a crossfade). ")
	p("Describe each scene change by its kind, cite the mid-change still for it and draw on its `evidence`: \"cut\" only where the table says cut, and never name a kind the table doesn't give. ")
	p("Word a `scale` change as what it is: say which part of the frame grows or shrinks while the rest holds, or which two windows swap by scale, never a zoom of the whole picture. ")
	p("A change of kind `change`, or any kind with confidence under %.1f, is uncertain: describe what the mid-change still shows, and say \"uncertain\" in that sentence or add an `uncertainty` entry naming its time (`validate` warns otherwise).\n\n", SureKind)
	p("| scene | start | end | comes in by | from | to | mid-change still | confidence | evidence |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range t.Scenes {
		if s.Transition == nil {
			p("| %d | %s | %s | %s | | | | | |\n", s.Index, secs(s.Start), secs(s.End), s.OpensWith)
			continue
		}
		tr := *s.Transition
		p("| %d | %s | %s | %s | %s | %s | %s | %.2f | %s |\n", s.Index, secs(s.Start), secs(s.End), tr.Kind, secs(tr.From), secs(tr.To), t.midStill(tr), tr.Confidence, tr.Evidence)
	}
	p("\n")

	p("### Camera (measured)\n\n")
	p("The camera's motion over each scene, measured region by region: hold, pan-left, pan-right, tilt-up, tilt-down, push-in, pull-out or drift (moving several ways at once) only when the whole frame moves; ")
	p("layer when part of the frame moves while a large part holds still (cards sliding under a fixed headline, a thread scrolling in a still phone), its `note` saying what holds and how the rest moves (a part its note doesn't name holding is not measured to hold); ")
	p("unclear when the picture changes in ways no move explains (a fade, graphics appearing, things changing shape). ")
	p("`amount` is how far it went: for a push-in or pull-out the factor the picture scales by (2.20× grows it, 0.75× shrinks it; the note says when a part, the subject, scales more than the frame); for any other move the shift, saying the side it is measured on: %% of the height for a tilt or a part moving up or down, else %% of the width. ")
	p("Camera motion comes from this table and the Scenes table, never from the stills alone:\n\n")
	p("- A push-in or pull-out row, a row whose note says \"as the scene table measures\", or a `push`, `pull`, `slide` or `scale` scene change is measured: describe it as measured, a push or pull quoting the table's × factor (a scale change's evidence names its own); when the note gives the fastest-growing part, add that the subject grows more than that; you needn't size its subject with `look`.\n")
	p("- Any other `layer`, pan or tilt row is stated only after you check it with `look` at its `from` and at its `to` with the same crops: one around a thing that should move, whose box shifts the way and about as far as the row says, and for a layer one around the part that should hold, whose box stays within about 0.5 %%. For a pan or tilt, where nothing holds, one crop is enough: the same crop at both ends, around a thing with clear edges, whose box shifts the row's way by about its amount (in %% of the side the amount names). If either end doesn't bear it out, leave the row out of the draft and name it, with its times, in `uncertainty`. A layer is no camera move: describe what moves and what holds, never a pan, tilt or zoom; a layer whose note says a part moves up, down, left or right is a move of that part at its size.\n")
	p("- At an unclear row claim no camera move; describe what changes.\n\n")
	p("| scene | from | to | camera | amount | note |\n|---|---|---|---|---|---|\n")
	for _, s := range t.Scenes {
		for _, c := range s.Camera {
			p("| %d | %s | %s | %s | %s | %s |\n", s.Index, secs(c.From), secs(c.To), c.Move, c.Size(), c.Note)
		}
	}
	p("\n")

	p("## Frames\n\nThese are the frames you may cite (plus any you fetch with `retake-video frames`). ")
	p("Look at every one. Every still is an exact frame: cite it by its seconds exactly as written here, never rounded; `retake-video frames` and `look` print the seconds and path of each still they write.\n\n")
	p("| seconds | scene | file |\n|---|---|---|\n")
	for _, f := range t.Frames {
		p("| %s | %d | %s |\n", secs(f.Seconds), t.sceneOf(f.Seconds), f.Path)
	}
	p("\n")

	p("## Measuring with look\n\n")
	p("Stills are scaled down and the eye misjudges size and place on them: measure, don't guess. ")
	p("`%s` writes the frame at `<seconds>` at full resolution, or the crop of it, and prints `seconds` (the exact frame's time), `path`, `width` and `height` (px of the image), `crop`, ", lookCmd(quote(t.Film)))
	p("`content` (the box around what stands out from the ground: `x`, `y`, `w`, `h` in %% of the frame; `clipped` names the edges of the crop it runs into, with `w` null when one is left or right, `h` null when one is top or bottom, and a `note`: widen the crop at those edges and look again, and when the note suggests `--ground '#hex'`, run it with that first; never quote a size from a clipped box, but a box clipped only at the left and right keeps its `h`; `ink`, the hex of its main colour), ")
	p("`mean`, `dominant` and `ground` (hex; the box is measured against `ground`, the dominant colour unless `--ground` names another). ")
	p("`--crop` takes the left, top, width and height of a region in %% of the frame (`--crop 30,40,40,20`) and measures inside it; `--grid` draws a labelled 10 %% grid; ")
	p("`--ground '#rrggbb'` (the hex quoted: Bash reads an unquoted # as a comment) names the ground when the thing fills most of the crop (a white window on a near-white ground, a white phone on violet) and the box comes out around the wrong side. ")
	p("Run it on the seconds of a still you cite. The frame becomes citable at the `seconds` it prints: cite it as printed.\n\n")
	p("- Every size, extent or position claim (spans, above centre, moved down, N %% tall) comes from `look` on the cited frame, with a crop around the thing or the grid, and gives the measured numbers from `content` (\"spans 36–64 %% of the width\" is `x` to `x`+`w`). Without a measured %%, use a softer word (\"a close shot of the phone\", \"a large headline\"), never \"fills\", \"covers\" or \"takes up half\".\n")
	p("- Type size: one measured height for the largest line of each kind of text (%s), the first main title always, never every string: the largest, not the first you meet (a poster's big title, not a small card title). Crop around one line with a margin on every side, check `clipped`, and `content.h` is its height in %% of the frame: the cap height on capitals; on a mixed-case line whose box takes in ascenders, call it \"ascender to baseline\", not cap height. ", kindList())
	p("`content.lines` lists each line of text in the box (`y`, `h` to its baseline, and `descender`, how far its g, p and y reach below): a line's type size is its `lines[].h`, descenders left out; when the note says the box spans N lines, take the line's own `lines[i].h`, never the box's `h`. ")
	p("Glow and blur make `content.h` too large: on glowing type, crop a single clean capital, measure it twice, and give the smaller of two readings. A crop through letters that touch or glow comes back clipped at the left and right: its `h` still stands as the cap height.\n")
	p("- Every hex for one element comes from `look --crop` on that element: its `dominant` on a crop that holds mostly that element (for type, a crop inside a heavy stroke). The measured palette below describes the overall ground and mood, never one element.\n")
	p("- Every quote of small text comes from a `look` crop on it, and a paragraph or long line from one full-resolution `look` crop holding all of it, word for word. Legible text is quoted, never left out as texture or too small.\n\n")

	stretches := func(us []Unseen) {
		p("| from | to | scenes |\n|---|---|---|\n")
		for _, u := range us {
			sc := make([]string, len(u.Scenes))
			for i, s := range u.Scenes {
				sc[i] = fmt.Sprint(s)
			}
			p("| %s | %s | %s |\n", secs(u.From), secs(u.To), strings.Join(sc, ", "))
		}
		p("\n")
	}
	p("## Unseen stretches\n\n")
	if len(t.Unseen) == 0 {
		p("None: no stretch longer than 2 s lacks a sampled frame.\n\n")
	} else {
		p("No sampled frame falls inside these stretches. Run `retake-video frames` on their scenes (step 2) and open the stills inside them; ")
		p("what you still haven't seen goes in `uncertainty`, never in a claim.\n\n")
		stretches(t.Unseen)
	}
	p("## Changing stretches\n\n")
	if len(t.Changing) == 0 {
		p("None measured: nowhere did things arrive on screen at more than one moment between two sampled frames.\n\n")
	} else {
		p("Between two sampled frames, things arrived on screen here at more than one moment: text typing on, lines or items arriving one after another. ")
		p("The sampled frames may show them half arrived. Run `retake-video frames` on their scenes (step 2) and open the stills inside them. ")
		p("Quote each stretch's text at its last legible state (see `onScreenText` below).\n\n")
		cs := make([]Unseen, len(t.Changing))
		for i, c := range t.Changing {
			cs[i] = Unseen{From: c.From, To: c.To, Scenes: c.Scenes}
		}
		stretches(cs)
	}
	t.arrivals(p)

	t.titleCards(p)
	t.endCard(p)
	p("## Sound (measured)\n\n")
	if t.Sound == nil {
		p("Not measured yet. Don't describe sound from the frames.\n\n")
	} else {
		js, _ := json.MarshalIndent(t.Sound, "", "  ")
		p("Measured from the mix by the CLI; refer to it, don't add to it from the frames.\n\n```json\n%s\n```\n\n", js)
	}

	p("## Colour (measured)\n\n")
	if t.Palette == nil {
		p("Not measured.\n\n")
	} else {
		p("The film's dominant colours, measured by the CLI over every analysed frame; share is the part of the picture a colour covers over the running time. ")
		p("They describe the overall ground and mood: name the grounds you see in the frames with these hex values rather than guessing them. A single element's hex comes from `look` on it, never from this table. ")
		p("Don't copy the table into the draft; the CLI adds the palette to the checked breakdown.\n\n")
		p("| colour | share |\n|---|---|\n")
		for _, c := range t.Palette.Colours {
			p("| %s | %.0f %% |\n", c.Hex, c.Share*100)
		}
		p("\n| scene | dominant colours |\n|---|---|\n")
		for _, s := range t.Palette.Scenes {
			cs := make([]string, len(s.Colours))
			for i, c := range s.Colours {
				cs[i] = fmt.Sprintf("%s %.0f %%", c.Hex, c.Share*100)
			}
			p("| %d | %s |\n", s.Index, strings.Join(cs, ", "))
		}
		p("\n")
	}

	p("## Draft format\n\n")
	p("Write one JSON object to `%s` with exactly three keys: `breakdown`, `acts` and `model`. ", t.Draft)
	p("Everything else (video facts, frameImages, unseen, speechState, method, sound, palette) the CLI fills in when the draft passes.\n\n")
	p("```json\n%s\n```\n\n", t.example())
	p("- `structure.type`: a short kebab-case name for the film's shape, e.g. `product-reveal`, `problem-solution`, `feature-tour`.\n")
	p("- `beats`: a beat is a scene-level unit of purpose, usually 1 to 3 per scene and rarely more than about twice the scene count (%d scenes here). ", len(t.Scenes))
	p("Moments inside a beat (a line landing, a zoom, a flash) go in its `shot`, not in beats of their own. ")
	p("Beats start on the scene changes in the table above. A content change within about 1 s before or after a scene change still starts its beat on the scene change; describe the lead-in in the neighbouring beat's `shot`. ")
	p("A beat starts elsewhere only for a clear new purpose inside a long scene, and then on the time of a still you cite. ")
	p("A beat may run across a scene change when the film's action carries across it. A still exactly on the edge between two beats belongs to the beat that starts there; the beat ending there may cite it too, for its on-screen text's last state only. A beat may also cite a still before its start, as the still at a of a \"between a and b s\" claim: any from the last still before the start that is sampled or cited elsewhere in the draft, up to the start. ")
	p("The first beat, the hook, is the opening seconds up to the first change of purpose (cards starting to rise, a line starting to type), never a whole scene, unless the first scene is short (about %g s or less): then the hook may be that whole scene. When it would run over %g s, end it at the first arrival, move or changing stretch after its first %g s that starts something new, and start the next beat there. ", CoarseHook, CoarseHook, HookLead)
	p("Every changing stretch, every arrival (see Arrivals) and every visible change of state (a title's colour flashing, a wireframe becoming a render, a ring shrinking) is described in some beat's `shot`, cited at stills before and after it.\n")
	p("- `beats[].shot`: framing, subject, motion, and how the scene changes, by the kind the Scenes table gives it: never write \"cut\" unless the table says cut, and give a dissolve or crossfade its from–to seconds and the pictures it leaves and lands on. ")
	p("A change runs before the new scene's start, so describe it, citing its mid-change still, in the beat that ends there. An uncertain change (kind `change`, or confidence under %.1f) is described by what its mid-change still shows and called uncertain. ", SureKind)
	p("Camera moves come from the Camera table as its section says: a push or pull with the table's factor, a `layer`, pan or tilt only once `look` bears it out at both ends, no move at an `unclear` row.\n")
	p("- When something happens (appears, turns black, lands, leaves): every time named in a sentence (\"cards at 0, 10.5 and 21 s\") is shown by a cited still. Fetch stills on both sides of it and write \"between a and b s\" only after opening both: the still at a must not show the change yet, and the still at b must show it. Or write \"by a s\" only when a is the first still of the scene that shows it and a cited still lies within %g s before it. ", ByWindow)
	p("Time something fading in at the first still where it is fully there. Never imply it started at the first still you happened to have.\n")
	p("- `beats[].purpose`: one of %s.\n", codeList(Purposes))
	p("- `beats[].onScreenText`: all the legible text the beat's stills show, not a selection (headlines, card texts, sidebar and list items, names, body and recap lines, counters and countdown digits), letter for letter with its case, punctuation and spelling (\"Let's goo!\"), several joined with \"; \", or `null` when there is none. ")
	p("Read small text with a `look` crop. Text is left out only when that crop shows it illegible, blurred or cut off, and then an `uncertainty` entry says so and names the crop's still. ")
	p("Cite each text at the first still where it can be read, and claim it no earlier. ")
	p("Quote each line complete, from the still where it is complete (for typed text, find it with `frames` on the changing stretch). ")
	p("Text that changes (typing on, counting) is quoted at its last state, from the last still where it still reads: at a cut, the last still of its scene (the dense `--step` stills before the cut); through a dissolve or fade, text may keep changing into it, so open the stills from the change's start to its end and take the last where the text still reads. Read it from a `look` crop on that still, cited with the claim; a line the film never completes is quoted as far as that still shows and marked \"(never completes)\". Any half-typed or running state is quoted from a `look` crop on its still. ")
	p("Typing on is usually a few letters at a time: write \"word by word\" only when stills show whole words arriving. A centred line grows from left of centre as it types: call it \"centred once complete\". ")
	p("When the checker rejects a text, correct it to what the still shows; never drop it. If a spelling stays unsure (a space you can't settle), quote the best reading and add an `uncertainty` entry for it.\n")
	p("- `typeTreatment.description`: fonts, case, weight, colour, position, and the height in %% of the frame of the largest line of each kind of text (%s), the first main title always, each in a sentence naming its kind and measured with `look` on a cited still (cap height, or \"ascender to baseline\" on mixed case).\n", kindList())
	p("- `colourAndGround.description`: the grounds and accents you see and how they change; the overall ground and mood with hex values from the measured palette, any single element's hex from `look` on it.\n")
	p("- `endCard`: `present: true` when the film closes on a held brand sign-off (a wordmark, a logo alone, or a lockup of logo and line): a held emblem or logo alone, even without words, is `present: true`. The description says which, ")
	p("and what it lacks (e.g. \"logo only, no line or link\"). `present: false` when the film ends with no held sign-off, a wordmark seen only while the camera still moves included; the description then says what the last shot shows.\n")
	p("- `borrow[].idea`: what to copy and roughly how long it takes, concrete and numeric (\"swap the wireframe for the render within about 0.6 s\", \"hold the finished line about 1 s\"), never a time in this film (\"complete at 56.000 s\"): leave the film's times to the beats. Describe only what its cited stills show: no counts or mechanisms the stills don't prove (not \"grows into\" when it fades through the ground). The checker judges borrow ideas too.\n")
	p("- `uncertainty`: plain strings, no `at`. Name every unseen stretch you did not look at, every uncertain scene change with its time, every text whose spelling stays unsure, and anything you could not tell from the frames. ")
	p("A local file has no brand, author or post to credit; that is not an uncertainty.\n")
	p("- `acts`: 1 to 4 titled acts. When the film has two or more chapter or title cards (see Title cards), an act starts at each, so no act swallows a card, and its title fits its card: `validate` fails otherwise. With none or one, use 2 to 4 acts that start at scene changes where the film's purpose changes; a single act only for a film under about 10 s.\n")
	p("- `model`: your model id, e.g. `claude-opus-5-5`.\n\n")

	p("## Rules `validate` enforces\n\n")
	p("`retake-video validate` lists every problem at once, each with its place (e.g. `breakdown.beats[2].at[1]`). The draft passes only when:\n\n")
	rules := []string{
		"The file is one JSON object with `breakdown`, `acts` and `model`, every field shown in the format above is present and no other: strings non-empty, `endCard.present` a boolean, `onScreenText` a string or null, `beats` and `borrow` with at least one item. Leave out the parts the CLI fills in.",
		"`breakdown.summary` starts with exactly: " + t.Opening,
		"Every claim carries a non-empty `at`: `structure`, `hook`, every beat, `typeTreatment`, `colourAndGround`, `endCard` and every `borrow` item. (`uncertainty` entries have none.)",
		fmt.Sprintf("Every `at` value is the time of a frame you were given: one listed above, or one fetched with `retake-video frames`, within %g s. Write times with 3 decimals as listed. No `at` list names the same time twice.", AtTolerance),
		"Every beat's `at` values lie inside its own `[startSeconds, endSeconds]`, or before its start no earlier than the last still before it that is sampled or cited elsewhere in the draft (the still at a of a \"between a and b s\"); stills fetched in between and cited nowhere else don't count.",
		fmt.Sprintf("Beats are in time order, each ends after it starts, each starts where the previous ends (no gap, no overlap), the first starts at 0 and the last ends at the film's end, %s s; all within %g s.", secs(t.Duration), EdgeTolerance),
		"Every beat's `purpose` is one of " + codeList(Purposes) + ".",
		fmt.Sprintf("There are %d to %d acts, each with a title, in order, contiguous, from 0 to %s s, within %g s.", MinActs, MaxActs, secs(t.Duration), EdgeTolerance),
		"`model` is a non-empty string.",
		"With text on screen, `typeTreatment.description` gives at least one height in % of the frame.",
		"An onset (\"from X s\", \"appears at X s\", \"arrives at X s\", \"complete at X s\", \"by X s\") is dated at a still only when its field cites the still just before X in the same scene (sampled or fetched) or an earlier one of that scene, or the sentence says \"between a and X s\": otherwise the thing may already show there. A state that begins at its scene's start (within a frame) needs no earlier still. " +
			"Open that still: cite the earliest still that shows the thing, or write \"between a and X s\" and cite both.",
		fmt.Sprintf("A quote marked unfinished (\"(never completes)\", \"(typing)\", \"unfinished\", \"cut off mid-word\") is cited at a still of its final state, within its beat: at a cut, one within %g s before its scene ends; through a dissolve or fade out of the scene, any from the change's start to its end, the last where the text still reads. The error names the span, the stills of it on disk and the `frames` command that fetches the stills through it; quote the fullest state those stills show.", LastStillSpan),
	}
	if k := t.EndCard; k != nil {
		rules = append(rules, fmt.Sprintf("`endCard.present` is true, since the film has an end-card candidate (%s–%s s, see End card), unless the description names that span and says it is not a sign-off.", secs(k.From), secs(k.To)))
	}
	for i, r := range rules {
		p("%d. %s\n", i+1, r)
	}
	p("\n`validate` also prints `warnings`, which don't fail the draft. Each says what to do; do it (a quote, a still or a measurement, not a long explanation), then validate again. They catch:\n\n")
	p("- more than %g beats per scene (over %d here): merge them;\n", BeatsPerScene, int(BeatsPerScene*float64(len(t.Scenes))))
	p("- a kind of text with no measured size: size its largest line, in a sentence naming the kind (\"In the phone, the chat bubble 'Hey' is 2.1 %%\");\n")
	p("- a \"by X s\" with no cited still within %g s before X: fetch one, or write \"between a and X s\";\n", ByWindow)
	p("- an uncertain scene change named as a sure kind: call it uncertain;\n")
	p("- text quoted in a changing stretch while a later still of it is cited nowhere: quote its last legible state;\n")
	p("- text left out (\"digits are not read\", \"no claim is made about the wording\", \"not all quoted\", \"treated as texture\", \"too small and blurred to read\"): quote it, or call it illegible, blurred or cut off and name the `look` crop's still in the same entry;\n")
	p("- a size by eye (\"fills the left half\", \"covers most of the frame\") with no measured %%: measure it or use a softer word;\n")
	p("- an arrival (see Arrivals) its beat cites no still of within %g s after it: see Arrivals;\n", ArrivalWindow)
	p("- a first beat over %g s that something arrives in after its first %g s: end the hook before it;\n", CoarseHook, HookLead)
	p("- a borrow idea naming a film time in seconds: describe the duration instead;\n")
	p("- a quote of %d words or more in a beat citing no `look` crop: crop it, cite the crop's still, and compare the quote word by word;\n", LongQuote)
	p("- claims changed since the last list marked sent to the checker (`claims --sent`), or no list marked at all: run `claims --changed`, give the checker the list, run `claims --sent`; `report` prints the same note.\n\n")

	p("## Writing honestly\n\n")
	p("- Describe only what the cited still shows, and cite it. Write each claim with that still open, not from memory of it. A claim about a moment you did not see is a guess: put it in `uncertainty` or look closer first.\n")
	p("- Name a thing by what the still shows (an orange wireframe, a white render, a grey shape), never as an object you guess it to be.\n")
	p("- Don't describe sound or music from the frames, and don't quote speech (speech is out of scope; `speechState` stays \"pending\").\n\n")

	p("## Blind re-check\n\n")
	p("Before `validate`, a checker who has seen neither the film nor the draft checks every claim against its stills.\n\n")
	p("1. Run `retake-video claims %s`. It writes `%s`: one numbered line per sentence of the draft's judgement, word for word, ", quote(t.Film), claimsPath(t.Draft))
	p("under a heading for the part of the draft it comes from (`breakdown.beats[2] (4.000–6.000 s)`), with the stills that part cites listed once: each `at` second's still and its `look` images still in use. ")
	p("It ends with the measured scene changes, camera, sound and palette, which the checker does not judge but judges a claim stating them against. ")
	p("Since the checker sees each sentence on its own, write each one in the draft as a single checkable statement, and cite every still it needs: the checker judges a sentence only by its field's `at` (the summary by the structure's), the picture before a change included. ")
	p("Fetch a still for every time it lists as unresolved (with `frames` or `look`), or cite another, then run it again.\n")
	p("2. Start a helper in the background on your own model (passed explicitly, e.g. `model: \"sonnet\"` for Sonnet 5.5, `model: \"opus\"` for Opus 5.5) with the brief below and, under it, the claims list pasted or its full path, and nothing else. ")
	p("At once, before its answer and before any edit, run `retake-video claims %s --sent`: it marks exactly the list last written as sent. Every list needs it, this first one too; until then `claims` prints `needsSent`. ", quote(t.Film))
	p("Without helpers, run `--sent`, then be the checker yourself in a fresh step: put the draft aside and reread only the claims list and the brief, opening every still it lists.\n")
	p("3. Act on every answer:\n")
	p("   - contradicted or not visible: when the answer differs from what you read, re-open that still yourself before you change the draft; checkers misread too. Then rewrite the claim to what the still shows, cite a still that shows it, or move it to `uncertainty`; a rejected on-screen text stays in `onScreenText`, corrected;\n")
	p("   - \"between a and b s\": if the still at a already shows the thing, or the one at b doesn't show it complete, re-date it;\n")
	p("   - `unquoted:`: quote each text it lists in that beat's `onScreenText` (read with a `look` crop when small), or add an `uncertainty` entry naming the text and the crop's still that shows it illegible, blurred or cut off; `claims` lists that entry as covered, and the checker stops listing its text.\n")
	p("4. Check what you changed: run `retake-video claims %s --changed`, which writes `%s` beside claims.md with only the claims new or changed since the last list marked sent, numbered as in claims.md, with their stills and each changed beat's text already quoted; hand `%s` over, not claims.md (rewritten in full, for reference only), and run `--sent` as in 2. ", quote(t.Film), ChangedFile, ChangedFile)
	p("`--sent` names any claim edited after the list was written (`changedSince`); the next `--changed` lists it. ")
	p("A claim you fixed only by citing more stills counts as unchanged unless it names their time: bring it back with `--also` and its number in the list the checker answered (`retake-video claims %s --changed --also 12,40`). ", quote(t.Film))
	p("Repeat 3 and 4 until the checker confirms every claim it gets, and make no edit after your last `claims --sent` (`validate` warns at `claims` when you do: run `--changed` and re-check again). Then run `validate`.\n\n")
	p("The checker's brief:\n\n```text\n%s```\n", CheckerBrief)
	return b.String()
}

// example is a draft for this film in the required shape, with this film's
// opening, length and frame times, for the agent to replace.
func (t Task) example() string {
	at := func(i int) float64 {
		if len(t.Frames) == 0 {
			return 0
		}
		return t.Frames[min(i, len(t.Frames)-1)].Seconds
	}
	first, last := at(0), at(len(t.Frames)-1)
	d := map[string]any{
		"breakdown": map[string]any{
			"summary":   t.Opening + " <one or two sentences: what the film is and how it moves>",
			"structure": map[string]any{"type": "<e.g. product-reveal>", "note": "<how the film is built>", "at": []float64{first, last}},
			"hook":      map[string]any{"onScreen": "<what the first seconds show>", "whyItHolds": "<why a viewer keeps watching>", "at": []float64{first}},
			"beats": []any{map[string]any{
				"startSeconds": 0.0, "endSeconds": round3(t.Duration), "purpose": "hook",
				"shot": "<the shot: framing, subject, motion>", "onScreenText": "<TEXT ON SCREEN; ANOTHER TEXT> or null",
				"at": []float64{first},
			}},
			"typeTreatment":   map[string]any{"description": "<fonts, case, colour, position, cap height about N% of the still's height>", "at": []float64{first}},
			"colourAndGround": map[string]any{"description": "<palette and backgrounds>", "at": []float64{first}},
			"endCard":         map[string]any{"present": true, "description": "<the closing frame>", "at": []float64{last}},
			"borrow":          []any{map[string]any{"idea": "<a concrete, numeric idea to reuse>", "at": []float64{first}}},
			"uncertainty":     []string{"<what could not be seen or told, e.g. an unseen stretch>"},
		},
		"acts":  []any{map[string]any{"title": "<act title>", "startSeconds": 0.0, "endSeconds": round3(t.Duration)}},
		"model": "<your model id>",
	}
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b)
}

func round3(x float64) float64 {
	var r float64
	fmt.Sscanf(secs(x), "%g", &r)
	return r
}

func trim(x float64) string {
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.3f", x), "0"), ".")
}

func codeList(xs []string) string {
	q := make([]string, len(xs))
	for i, x := range xs {
		q[i] = "`" + x + "`"
	}
	return strings.Join(q, ", ")
}

// endCard writes the End card section.
func (t Task) endCard(p func(string, ...any)) {
	p("## End card\n\n")
	k := t.EndCard
	if k == nil {
		p("No candidate: the film's last picture doesn't hold still for %g s before it ends (or goes black).\n\n", analyze.EndHoldSeconds)
		return
	}
	p("Candidate: the last held picture that isn't plain, from %s to %s s (%.1f s)", secs(k.From), secs(k.To), k.To-k.From)
	if k.Still > 0 {
		p(", still at %s s", secs(k.Still))
	}
	if c := k.ScaleIn; c != nil {
		way, ing := fmt.Sprintf("grows %.2fx", c.Scale), "growing"
		switch {
		case c.Scale < 1:
			way, ing = fmt.Sprintf("shrinks to %.2fx", c.Scale), "shrinking"
		case c.Scale == 1:
			way, ing = "moves into place", "moving into place"
		}
		what := "the picture"
		if c.By == "content" {
			what = "what stands out from the plain ground (the logo, mark or words)"
		}
		p(". Before it %s %s from %s to %s s", what, way, secs(c.From), secs(c.To))
		if c.FromBox != nil && c.ToBox != nil {
			p(" (its box %.1f × %.1f %% of the frame's width × height at %s s, %.1f × %.1f %% at %s s)", c.FromBox.W, c.FromBox.H, secs(c.From), c.ToBox.W, c.ToBox.H, secs(c.To))
		}
		p(" and holds from %s s: describe the end card as %s over those times", secs(k.From), ing)
		if c.FromBox != nil && c.ToBox != nil {
			p(", quoting those box sizes,")
		}
		p(" then holding from %s s", secs(k.From))
	}
	if !k.StartSampled {
		for _, sc := range t.Scenes {
			if k.From >= sc.Start-1e-6 && k.From < sc.End {
				p(". No sampled frame shows its start: fetch it with retake-video frames %s %d --from %s --to %s and cite that still for where it starts", quote(t.Film), sc.Index, secs(k.From), secs(k.From+0.01))
				break
			}
		}
	}
	p(". Look at it: a held logo, emblem or wordmark, with or without words, is the end card, so `endCard.present` is true. ")
	p("If it isn't a brand sign-off, set present to false and say so in the description, naming its span (%s–%s s), the words \"not a sign-off\", and what it is; `validate` fails otherwise.\n\n", secs(k.From), secs(k.To))
}

// titleCards writes the Title cards section.
func (t Task) titleCards(p func(string, ...any)) {
	p("## Title cards\n\n")
	if len(t.TitleCards) == 0 {
		p("None measured: no text held on a plain ground.\n\n")
		return
	}
	p("Measured title cards: text on a plain ground, held. Quote each one's text in its beat (typed text at its last legible state). ")
	if len(t.TitleCards) >= 2 {
		p("With %d of them, an act starts at each one, at its start as listed (within %g s); `validate` fails otherwise.\n\n", len(t.TitleCards), EdgeTolerance)
	} else {
		p("With only one, acts need not start at it: split them at scene changes where the film's purpose changes.\n\n")
	}
	p("| start | end | types on |\n|---|---|---|\n")
	for _, c := range t.TitleCards {
		typed := "no"
		if c.TypesOn {
			typed = "yes"
		}
		p("| %s | %s | %s |\n", secs(c.Start), secs(c.End), typed)
	}
	p("\n")
}
