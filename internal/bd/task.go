package bd

import (
	"encoding/json"
	"fmt"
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
	// Changing are stretches where the picture keeps changing locally
	// between two sampled frames (text typing on, small things arriving).
	Changing []Changing
	// Sound is the measured sound section (ticket #8). nil: not measured yet.
	Sound any
	// Palette is the measured colour palette. nil: not measured.
	Palette *analyze.Palette
}

// Scene is one measured scene.
type Scene struct {
	Index     int     `json:"index"`
	Start     float64 `json:"start"`
	End       float64 `json:"end"`
	OpensWith string  `json:"opensWith"`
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

// CloserScenes are the scenes to run `frames` on before writing: every scene
// with an unseen or a changing stretch, plus the first (the hook) and the
// last (the end card), in order.
func CloserScenes(scenes int, unseen []Unseen, changing []Changing) []int {
	if scenes < 1 {
		return []int{}
	}
	want := map[int]bool{1: true, scenes: true}
	for _, u := range unseen {
		for _, s := range u.Scenes {
			want[s] = true
		}
	}
	for _, c := range changing {
		for _, s := range c.Scenes {
			want[s] = true
		}
	}
	out := []int{}
	for s := 1; s <= scenes; s++ {
		if want[s] {
			out = append(out, s)
		}
	}
	return out
}

// NextSteps are the steps that follow preparing, in order; closer are the
// scenes to run `frames` on (CloserScenes).
func NextSteps(film, draft string, closer []int) []string {
	q := quote(film)
	runs := make([]string, len(closer))
	for i, s := range closer {
		runs[i] = fmt.Sprintf("retake-video frames %s %d", q, s)
	}
	return []string{
		"Open and look at every frame in the task file's Frames table.",
		"Before writing, look closer: run " + strings.Join(runs, ", then ") + ", one after another (every scene with an unseen or changing stretch, plus the first and last scenes for the hook and the end card). " +
			"Each run prints every still's seconds and path. Open the stills inside the unseen and changing stretches and those of the hook and the end card; cite a still by its seconds. " +
			"For a move no still shows, retake-video clip " + q + " <scene> writes a silent MP4 (not citable).",
		"Write the draft breakdown to " + draft + ", describing only what the cited stills show.",
		"Verify before validating: for every text, position, size and colour claim, reopen the still each of its `at` times names and check the claim against it. Fix the claim, cite the still that does show it, or move it to `uncertainty`.",
		"retake-video validate " + q + " — fix every error it lists and run it again until it passes; act on any warnings.",
		"retake-video breakdown " + q + " then returns the checked breakdown (state: ready).",
	}
}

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
	for i, s := range NextSteps(t.Film, t.Draft, CloserScenes(len(t.Scenes), t.Unseen, t.Changing)) {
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
			"Measure type on the still you cite: cap height as a share of the still's height, e.g. a capital 54 px tall in a %d px still is %.1f %%.\n",
			t.StillWidth, t.StillHeight, t.Width, t.Height, t.StillHeight, 5400/float64(t.StillHeight))
	}
	p("- Sound: %s\n- Scenes: %d\n- Sampled frames: %d\n\n", audio, len(t.Scenes), len(t.Frames))
	p("The summary must open with exactly this sentence, then one or two sentences of your own:\n\n")
	p("    %s\n\n", t.Opening)

	p("## Scenes\n\n| scene | start | end | opens with |\n|---|---|---|---|\n")
	for _, s := range t.Scenes {
		p("| %d | %s | %s | %s |\n", s.Index, secs(s.Start), secs(s.End), s.OpensWith)
	}
	p("\n")

	p("## Frames\n\nThese are the frames you may cite (plus any you fetch with `retake-video frames`). ")
	p("Look at every one. Cite a frame by its seconds, exactly as written here; `retake-video frames` prints the seconds and path of each still it writes.\n\n")
	p("| seconds | scene | file |\n|---|---|---|\n")
	for _, f := range t.Frames {
		p("| %s | %d | %s |\n", secs(f.Seconds), t.sceneOf(f.Seconds), f.Path)
	}
	p("\n")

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
		p("None measured: no stretch where the picture keeps changing locally between two sampled frames.\n\n")
	} else {
		p("Between two sampled frames the picture keeps changing locally here: text typing on, a line or a small element arriving, a state that lasts a few frames. ")
		p("The sampled frames may show it half done. Run `retake-video frames` on their scenes (step 2) and open the stills inside them.\n\n")
		cs := make([]Unseen, len(t.Changing))
		for i, c := range t.Changing {
			cs[i] = Unseen{From: c.From, To: c.To, Scenes: c.Scenes}
		}
		stretches(cs)
	}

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
		p("Ground `colourAndGround` in these: name the colours and grounds you see in the frames, and use these hex values rather than guessing them. ")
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
	p("Put each beat edge on a scene change or on the time of a still you cite, never on a guess between two stills. ")
	p("A beat may cross a scene edge in the table above when the film's action carries across it. A still exactly on the edge between two beats belongs to the beat that starts there.\n")
	p("- `beats[].purpose`: one of %s.\n", codeList(Purposes))
	p("- `beats[].onScreenText`: the words on screen in that beat as a string, several joined with \"; \", or `null` when there is no text. ")
	p("Quote each line complete, from the still where it is complete (for typed text, find it with `frames` on the changing stretch). ")
	p("Quote a partial line only when the film never completes it, and say so in `shot` or `uncertainty`.\n")
	p("- `typeTreatment.description`: fonts, case, weight, colour, position, and cap height as a share of the still's height, measured on a cited still.\n")
	p("- `colourAndGround.description`: ground it in the measured colours below: name the grounds and accents you see in the frames, with hex values from the measured palette, not estimates by eye.\n")
	p("- `endCard`: `present: true` when the film closes on a held brand sign-off (a wordmark, a logo alone, or a lockup of logo and line); the description says which, ")
	p("and what it lacks (e.g. \"logo only, no line or link\"). `present: false` when the film ends mid-action with no held sign-off; the description then says what the last shot shows.\n")
	p("- `borrow[].idea`: concrete and numeric, e.g. \"swap the wireframe for the render within about 0.6 s\".\n")
	p("- `uncertainty`: plain strings, no `at`. Name every unseen stretch you did not look at, and anything you could not tell from the frames. ")
	p("A local file has no brand, author or post to credit; that is not an uncertainty.\n")
	p("- `acts`: 1 to 4 titled acts.\n")
	p("- `model`: your model id, e.g. `claude-opus-5-5`.\n\n")

	p("## Rules `validate` enforces\n\n")
	p("`retake-video validate` lists every problem at once, each with its place (e.g. `breakdown.beats[2].at[1]`). The draft passes only when:\n\n")
	rules := []string{
		"The file is one JSON object with `breakdown`, `acts` and `model`, every field shown in the format above is present and no other: strings non-empty, `endCard.present` a boolean, `onScreenText` a string or null, `beats` and `borrow` with at least one item. Leave out the parts the CLI fills in.",
		"`breakdown.summary` starts with exactly: " + t.Opening,
		"Every claim carries a non-empty `at`: `structure`, `hook`, every beat, `typeTreatment`, `colourAndGround`, `endCard` and every `borrow` item. (`uncertainty` entries have none.)",
		fmt.Sprintf("Every `at` value is the time of a frame you were given: one listed above, or one fetched with `retake-video frames`, within %g s. Write times with 3 decimals as listed. No `at` list names the same time twice.", AtTolerance),
		"Every beat's `at` values lie inside its own `[startSeconds, endSeconds]`.",
		fmt.Sprintf("Beats are in time order, each ends after it starts, each starts where the previous ends (no gap, no overlap), the first starts at 0 and the last ends at the film's end, %s s; all within %g s.", secs(t.Duration), EdgeTolerance),
		"Every beat's `purpose` is one of " + codeList(Purposes) + ".",
		fmt.Sprintf("There are %d to %d acts, each with a title, in order, contiguous, from 0 to %s s, within %g s.", MinActs, MaxActs, secs(t.Duration), EdgeTolerance),
		"`model` is a non-empty string.",
	}
	for i, r := range rules {
		p("%d. %s\n", i+1, r)
	}
	p("\n`validate` also prints `warnings`, which don't fail the draft: more than %g beats per scene (over %d here) means the beats are finer than scene-level units of purpose; merge them as the warning says.\n\n",
		BeatsPerScene, int(BeatsPerScene*float64(len(t.Scenes))))

	p("## Writing honestly\n\n")
	p("- Describe only what the cited still shows, and cite it. Write each claim with that still open, not from memory of it. A claim about a moment you did not see is a guess: put it in `uncertainty` or look closer first.\n")
	p("- Before `validate`, verify: reopen the cited still for every text, position, size and colour claim and check the claim against it.\n")
	p("- Don't describe sound or music from the frames, and don't quote speech (speech is out of scope; `speechState` stays \"pending\").\n")
	p("- Quote on-screen text exactly, with its case and punctuation.\n")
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
