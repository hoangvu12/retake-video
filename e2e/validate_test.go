package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type problemOut struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

type validateOut struct {
	Valid   bool         `json:"valid"`
	Draft   string       `json:"draft"`
	Checked string       `json:"checked"`
	Errors  []problemOut `json:"errors"`
	Error   string       `json:"error"`
}

type checkedOut struct {
	Key struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"key"`
	Title     string  `json:"title"`
	URL       *string `json:"url"`
	SourceURL *string `json:"sourceUrl"`
	State     string  `json:"state"`
	Video     struct {
		URL             string  `json:"url"`
		Role            string  `json:"role"`
		DurationSeconds float64 `json:"durationSeconds"`
	} `json:"video"`
	Breakdown struct {
		Summary string `json:"summary"`
		Beats   []struct {
			StartSeconds float64   `json:"startSeconds"`
			EndSeconds   float64   `json:"endSeconds"`
			Purpose      string    `json:"purpose"`
			OnScreenText *string   `json:"onScreenText"`
			At           []float64 `json:"at"`
		} `json:"beats"`
		Uncertainty []string `json:"uncertainty"`
	} `json:"breakdown"`
	Acts []struct {
		Title string `json:"title"`
	} `json:"acts"`
	FrameImages []struct {
		Seconds float64 `json:"seconds"`
		URL     string  `json:"url"`
	} `json:"frameImages"`
	SpeechState string      `json:"speechState"`
	Unseen      []unseenOut `json:"unseen"`
	Method      struct {
		Rubric        string `json:"rubric"`
		Model         string `json:"model"`
		SampledFrames int    `json:"sampledFrames"`
		CreatedAt     string `json:"createdAt"`
		Note          string `json:"note"`
	} `json:"method"`
}

// cutsDraft is a valid hand-written draft for FilmCuts (scenes at 0, 2 and 4
// s, 6 s long): one beat and one act per scene, each beat citing the frames
// sampled inside it.
func cutsDraft(t *testing.T, p prepareOut) map[string]any {
	t.Helper()
	if len(p.Scenes) != 3 {
		t.Fatalf("scenes %+v, want 3", p.Scenes)
	}
	inScene := func(i int) []any {
		var at []any
		for _, fr := range p.Frames {
			if fr.Seconds >= p.Scenes[i].Start && fr.Seconds < p.Scenes[i].End {
				at = append(at, fr.Seconds)
			}
		}
		if len(at) == 0 {
			t.Fatalf("no sampled frame in scene %d: %+v", i+1, p.Frames)
		}
		return at
	}
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	dur := p.Video.DurationSeconds
	beat := func(i int, purpose string, text any) map[string]any {
		return map[string]any{
			"startSeconds": p.Scenes[i].Start, "endSeconds": p.Scenes[i].End, "purpose": purpose,
			"shot": "a full-frame test picture", "onScreenText": text, "at": inScene(i),
		}
	}
	if p.Scenes[2].End != dur {
		t.Fatalf("last scene ends at %.3f, film at %.3f", p.Scenes[2].End, dur)
	}
	return map[string]any{
		"breakdown": map[string]any{
			"summary":   p.SummaryOpening + " A test pattern cuts to blue, then to bars.",
			"structure": map[string]any{"type": "feature-tour", "note": "three held pictures", "at": []any{first, last}},
			"hook":      map[string]any{"onScreen": "a moving test pattern", "whyItHolds": "it moves", "at": []any{first}},
			"beats": []any{
				beat(0, "hook", nil),
				beat(1, "claim", "BLUE"),
				beat(2, "brand", nil),
			},
			"typeTreatment":   map[string]any{"description": "white capitals, cap height 12 % of the frame's height", "at": []any{first}},
			"colourAndGround": map[string]any{"description": "saturated test colours", "at": []any{first, last}},
			"endCard":         noEndCard(p, "the film ends on bars", last),
			"borrow":          []any{map[string]any{"idea": "hold each picture for 2 s", "at": []any{first}}},
			"uncertainty":     []any{},
		},
		"acts": []any{
			map[string]any{"title": "Pattern", "startSeconds": 0.0, "endSeconds": p.Scenes[1].Start},
			map[string]any{"title": "Colour", "startSeconds": p.Scenes[1].Start, "endSeconds": dur},
		},
		"model": "claude-opus-5-5",
	}
}

func writeDraft(t *testing.T, p prepareOut, d any) {
	t.Helper()
	b, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Draft, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// invalid runs validate, requires it to fail with a JSON error list, and
// returns the list.
func invalid(t *testing.T, e *testkit.Env, film string) []problemOut {
	t.Helper()
	r := e.Run("validate", film)
	if r.Code != 1 {
		t.Fatalf("validate: exit %d, want 1\nstdout: %s\nstderr: %s", r.Code, r.Stdout, r.Stderr)
	}
	var v validateOut
	r.Decode(t, &v)
	if v.Valid || len(v.Errors) == 0 || v.Error == "" {
		t.Fatalf("validate output %+v: want valid false, an error and an error list", v)
	}
	for _, p := range v.Errors {
		if !strings.Contains(v.Error, p.Path+": "+p.Message) {
			t.Errorf("error text %q lacks %q", v.Error, p.Path+": "+p.Message)
		}
	}
	return v.Errors
}

// hasProblem reports whether a problem sits at path with every word in its
// message.
func hasProblem(ps []problemOut, path string, words ...string) bool {
	return slices.ContainsFunc(ps, func(p problemOut) bool {
		if p.Path != path {
			return false
		}
		for _, w := range words {
			if !strings.Contains(p.Message, w) {
				return false
			}
		}
		return true
	})
}

func wantProblem(t *testing.T, ps []problemOut, path string, words ...string) {
	t.Helper()
	if !hasProblem(ps, path, words...) {
		t.Errorf("want a problem at %s mentioning %q; got %+v", path, words, ps)
	}
}

func beats(d map[string]any) []any { return d["breakdown"].(map[string]any)["beats"].([]any) }
func beatAt(d map[string]any, i int) map[string]any {
	return beats(d)[i].(map[string]any)
}

func TestAValidDraftPassesAndIsCompletedWithTheMeasuredParts(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := prepare(t, e, film)
	d := cutsDraft(t, p)
	writeDraft(t, p, d)

	v := testkit.JSON[validateOut](e, "validate", film)
	if !v.Valid || len(v.Errors) != 0 || v.Checked == "" {
		t.Fatalf("validate %+v: want valid with a checked file", v)
	}
	var c checkedOut
	b, err := os.ReadFile(v.Checked)
	if err != nil {
		t.Fatal(err)
	}
	(testkit.Result{Stdout: string(b)}).Decode(t, &c)

	if c.State != "ready" || c.Key.Kind != p.Key.Kind || c.Key.ID != p.Key.ID || c.Title != "cuts" {
		t.Errorf("key %+v, title %q, state %q", c.Key, c.Title, c.State)
	}
	if c.URL != nil || c.SourceURL != nil {
		t.Errorf("a local film has no url or sourceUrl: %v %v", c.URL, c.SourceURL)
	}
	if c.Video.Role != "analysis" || c.Video.URL != film || c.Video.DurationSeconds != 6 {
		t.Errorf("video %+v", c.Video)
	}
	if c.SpeechState != "pending" {
		t.Errorf("speechState %q, want pending", c.SpeechState)
	}
	if c.Unseen == nil || len(c.Unseen) != 0 {
		t.Errorf("unseen %v, want an empty list", c.Unseen)
	}
	if c.Method.Rubric != "video-direction-v1-r2" || c.Method.Model != "claude-opus-5-5" ||
		c.Method.SampledFrames != p.SampledFrames || c.Method.Note == "" {
		t.Errorf("method %+v", c.Method)
	}
	if ts, err := time.Parse(time.RFC3339, c.Method.CreatedAt); err != nil || time.Since(ts) > time.Hour {
		t.Errorf("createdAt %q: %v", c.Method.CreatedAt, err)
	}
	// The agent's part is kept as written.
	if c.Breakdown.Summary != d["breakdown"].(map[string]any)["summary"] || len(c.Breakdown.Beats) != 3 || len(c.Acts) != 2 {
		t.Errorf("breakdown %+v, acts %+v", c.Breakdown, c.Acts)
	}
	if c.Breakdown.Beats[0].OnScreenText != nil || c.Breakdown.Beats[1].OnScreenText == nil || *c.Breakdown.Beats[1].OnScreenText != "BLUE" {
		t.Errorf("onScreenText should stay null or the text: %+v", c.Breakdown.Beats)
	}
	if c.Breakdown.Uncertainty == nil {
		t.Errorf("uncertainty should be a list")
	}
	// One frame image per cited second, each a sampled still, in time order.
	cited := map[float64]bool{}
	for _, bt := range c.Breakdown.Beats {
		for _, a := range bt.At {
			cited[a] = true
		}
	}
	cited[p.Frames[0].Seconds] = true
	cited[p.Frames[len(p.Frames)-1].Seconds] = true
	if len(c.FrameImages) != len(cited) {
		t.Errorf("%d frame images %+v for %d cited seconds", len(c.FrameImages), c.FrameImages, len(cited))
	}
	for i, fi := range c.FrameImages {
		if !cited[fi.Seconds] || (i > 0 && fi.Seconds <= c.FrameImages[i-1].Seconds) {
			t.Errorf("frame image %+v is not a cited second in order", fi)
		}
		if !slices.Contains(p.Frames, sampledFrame{Seconds: fi.Seconds, Path: fi.URL}) {
			t.Errorf("frame image %+v is not the sampled still at that second", fi)
		}
	}
}

func TestAfterAPassBreakdownReturnsTheCheckedBreakdown(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := prepare(t, e, film)
	writeDraft(t, p, cutsDraft(t, p))
	v := testkit.JSON[validateOut](e, "validate", film)

	ready := testkit.JSON[checkedOut](e, "breakdown", film)
	if ready.State != "ready" || ready.Method.Rubric != "video-direction-v1-r2" || len(ready.FrameImages) == 0 {
		t.Errorf("breakdown after a pass: %+v", ready)
	}
	b, _ := os.ReadFile(v.Checked)
	var onDisk checkedOut
	(testkit.Result{Stdout: string(b)}).Decode(t, &onDisk)
	j1, _ := json.Marshal(onDisk)
	j2, _ := json.Marshal(ready)
	if string(j1) != string(j2) {
		t.Errorf("breakdown printed %+v, checked file holds %+v", ready, onDisk)
	}

	// Scenes now carry the checked beats that overlap them.
	s := scenesOf(t, e, film)
	for i, sc := range s.Scenes {
		if len(sc.Beats) != 1 {
			t.Fatalf("scene %d beats %+v, want the one beat over it", sc.Index, sc.Beats)
		}
		bt := sc.Beats[0].(map[string]any)
		if bt["start"] != p.Scenes[i].Start || bt["end"] != p.Scenes[i].End || bt["purpose"] == nil || bt["shot"] == nil {
			t.Errorf("scene %d beat %v", sc.Index, bt)
		}
	}
}

// oneBeatDraft is a valid draft for any prepared film: one beat and one act
// over the whole film, citing every sampled frame.
func oneBeatDraft(p prepareOut) map[string]any {
	var all []any
	for _, fr := range p.Frames {
		all = append(all, fr.Seconds)
	}
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	dur := p.Video.DurationSeconds
	return map[string]any{
		"breakdown": map[string]any{
			"summary":         p.SummaryOpening + " One held shape.",
			"structure":       map[string]any{"type": "product-reveal", "note": "one beat", "at": []any{first}},
			"hook":            map[string]any{"onScreen": "a test picture", "whyItHolds": "it moves", "at": []any{first}},
			"beats":           []any{map[string]any{"startSeconds": 0, "endSeconds": dur, "purpose": "hook", "shot": "test pictures", "onScreenText": nil, "at": all}},
			"typeTreatment":   map[string]any{"description": "white capitals, cap height 12 % of the frame's height", "at": []any{first}},
			"colourAndGround": map[string]any{"description": "test colours", "at": []any{first}},
			"endCard":         noEndCard(p, "none", last),
			"borrow":          []any{map[string]any{"idea": "cut every 2 s", "at": []any{first}}},
			"uncertainty":     []any{"nothing about sound is told by the frames"},
		},
		"acts":  []any{map[string]any{"title": "All", "startSeconds": 0, "endSeconds": dur}},
		"model": "claude-sonnet-5-5",
	}
}

func TestTheCheckedBreakdownCarriesTheMeasuredSound(t *testing.T) {
	e := testkit.New(t)
	for _, tc := range []struct {
		f        testkit.Film
		hasAudio bool
	}{{testkit.FilmSound, true}, {testkit.FilmNoAudio, false}} {
		t.Run(tc.f.Name, func(t *testing.T) {
			film := tc.f.Path(t)
			p := prepare(t, e, film)
			writeDraft(t, p, oneBeatDraft(p))
			testkit.JSON[validateOut](e, "validate", film)
			var c struct {
				Sound map[string]any `json:"sound"`
			}
			e.MustRun("breakdown", film).Decode(t, &c)
			if c.Sound == nil || c.Sound["hasAudio"] != tc.hasAudio {
				t.Fatalf("sound %v, want hasAudio %v", c.Sound, tc.hasAudio)
			}
			if tc.hasAudio {
				hits, _ := c.Sound["hits"].([]any)
				if len(hits) == 0 {
					t.Errorf("sound %v should list the hits", c.Sound)
				}
			} else if c.Sound["note"] != "The film has no audio stream." {
				t.Errorf("sound %v should say the film has no audio stream", c.Sound)
			}
		})
	}
}

// preparedCuts prepares FilmCuts and returns its film argument, the prepare
// output and a valid draft to break.
func preparedCuts(t *testing.T) (*testkit.Env, string, prepareOut, map[string]any) {
	t.Helper()
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := prepare(t, e, film)
	return e, film, p, cutsDraft(t, p)
}

func TestCitingAFrameNeverShownFailsNamingTheFieldAndTime(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	b := beatAt(d, 1)
	b["at"] = append(b["at"].([]any), 2.13)
	writeDraft(t, p, d)
	ps := invalid(t, e, film)
	wantProblem(t, ps, "breakdown.beats[1].at[1]", "2.130", "not a frame you were shown", "nearest")
	if len(ps) != 1 {
		t.Errorf("want only that problem, got %+v", ps)
	}
	if _, err := os.Stat(filepath.Join(p.Folder, "breakdown.json")); err == nil {
		t.Errorf("a failing draft must not leave a checked breakdown")
	}
}

func TestABeatCitingOutsideItsRangeFailsNamingTheBeat(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 2)["at"] = []any{p.Frames[0].Seconds}
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.beats[2].at[0]", "outside this beat", "4.000–6.000")
}

func TestBeatsThatDoNotCoverTheFilmFailWithASpecificMessage(t *testing.T) {
	cases := []struct {
		name  string
		edit  func(d map[string]any)
		path  string
		words []string
	}{
		{"gap", func(d map[string]any) { beatAt(d, 1)["startSeconds"] = 2.5 }, "breakdown.beats[1].startSeconds", []string{"gap of 0.500 s", "beats[0]"}},
		{"overlap", func(d map[string]any) { beatAt(d, 1)["endSeconds"] = 4.5 }, "breakdown.beats[2].startSeconds", []string{"overlaps", "beats[1]", "0.500 s"}},
		{"wrong start", func(d map[string]any) { beatAt(d, 0)["startSeconds"] = 0.5 }, "breakdown.beats[0].startSeconds", []string{"must start at 0"}},
		{"wrong end", func(d map[string]any) { beatAt(d, 2)["endSeconds"] = 5.5 }, "breakdown.beats[2].endSeconds", []string{"film's end", "6.000"}},
	}
	e, film, p, _ := preparedCuts(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := cutsDraft(t, p)
			tc.edit(d)
			writeDraft(t, p, d)
			wantProblem(t, invalid(t, e, film), tc.path, tc.words...)
		})
	}
}

func TestAWrongSummaryOpeningFails(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	d["breakdown"].(map[string]any)["summary"] = "6.0 s, 16:9, 4 scenes, a change every 1.5 s. Wrong count."
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.summary", p.SummaryOpening)
}

func TestFiveActsFail(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	var acts []any
	for i := range 5 {
		acts = append(acts, map[string]any{"title": "act", "startSeconds": float64(i) * 1.2, "endSeconds": float64(i+1) * 1.2})
	}
	d["acts"] = acts
	writeDraft(t, p, d)
	ps := invalid(t, e, film)
	wantProblem(t, ps, "acts", "5 acts", "1 to 4")
	if len(ps) != 1 {
		t.Errorf("five contiguous acts should fail only on the count: %+v", ps)
	}
}

func TestActsThatDoNotCoverTheFilmFail(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	d["acts"].([]any)[1].(map[string]any)["endSeconds"] = 5.0
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "acts[1].endSeconds", "film's end")
}

func TestMissingAndMalformedFieldsAreAllListedAtOnce(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	b := d["breakdown"].(map[string]any)
	delete(b["hook"].(map[string]any), "whyItHolds")
	b["endCard"].(map[string]any)["present"] = "yes"
	b["structure"].(map[string]any)["at"] = []any{}
	beatAt(d, 0)["purpose"] = "intro"
	beatAt(d, 1)["onScreenText"] = []any{"BLUE"}
	b["borrowIdeas"] = []any{}
	d["method"] = map[string]any{}
	delete(d, "model")
	writeDraft(t, p, d)
	ps := invalid(t, e, film)
	wantProblem(t, ps, "breakdown.hook.whyItHolds", "missing")
	wantProblem(t, ps, "breakdown.endCard.present", "true or false")
	wantProblem(t, ps, "breakdown.structure.at", "empty")
	wantProblem(t, ps, "breakdown.beats[0].purpose", `"intro"`, "hook")
	wantProblem(t, ps, "breakdown.beats[1].onScreenText", "string", "null")
	wantProblem(t, ps, "breakdown.borrowIdeas", "not a field")
	wantProblem(t, ps, "method", "filled in by the CLI")
	wantProblem(t, ps, "model", "missing")
}

func TestADraftThatIsNotJSONFails(t *testing.T) {
	e, film, p, _ := preparedCuts(t)
	if err := os.WriteFile(p.Draft, []byte(`{"breakdown": `), 0o644); err != nil {
		t.Fatal(err)
	}
	wantProblem(t, invalid(t, e, film), "draft", "not valid JSON")
}

func TestValidateBeforePreparingOrWritingSaysWhatToDo(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	r := e.Run("validate", film)
	if r.Code != 1 || !strings.Contains(r.Stdout, "retake-video breakdown") {
		t.Errorf("validate before prepare: exit %d, %s", r.Code, r.Stdout)
	}
	prepare(t, e, film)
	r = e.Run("validate", film)
	if r.Code != 1 || !strings.Contains(r.Stdout, "draft.json") {
		t.Errorf("validate before writing: exit %d, %s", r.Code, r.Stdout)
	}
}

func TestAFrameFetchedWithFramesBecomesCitable(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	// 2.24 s (frame 56 at 25 fps, the frame nearest 2.25) is a quarter
	// second into scene 2: not sampled, but `frames 2` gives it.
	b := beatAt(d, 1)
	b["at"] = append(b["at"].([]any), 2.24)
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.beats[1].at[1]", "2.240")

	fr := testkit.JSON[framesOut](e, "frames", film, "2")
	v := testkit.JSON[validateOut](e, "validate", film)
	c := testkit.JSON[checkedOut](e, "breakdown", film)
	if !v.Valid || c.State != "ready" {
		t.Fatalf("validate %+v, breakdown state %q", v, c.State)
	}
	found := false
	for _, fi := range c.FrameImages {
		if fi.Seconds == 2.24 {
			found = slices.ContainsFunc(fr.Frames, func(f frameOut) bool { return f.Path == fi.URL })
		}
	}
	if !found {
		t.Errorf("frame images %+v should hold the fetched still at 2.240", c.FrameImages)
	}
}

func TestTheSameFrameCitedTwiceInOneAtListFails(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	b := beatAt(d, 1)
	at := b["at"].([]any)
	b["at"] = append(at, at[0])
	writeDraft(t, p, d)
	ps := invalid(t, e, film)
	wantProblem(t, ps, fmt.Sprintf("breakdown.beats[1].at[%d]", len(at)), fmt.Sprintf("%.3f", at[0]), "twice", "at[0]")
	if len(ps) != 1 {
		t.Errorf("want only that problem, got %+v", ps)
	}
}

// evenBeats replaces d's beats with n beats of equal length over FilmCuts,
// each citing the quarter-second still at its start (fetched with frames).
func evenBeats(d map[string]any, n int, dur float64) {
	var bs []any
	step := dur / float64(n)
	for i := range n {
		start := float64(i) * step
		bs = append(bs, map[string]any{
			"startSeconds": start, "endSeconds": float64(i+1) * step, "purpose": "proof",
			"shot": "a test picture", "onScreenText": nil, "at": []any{start},
		})
	}
	d["breakdown"].(map[string]any)["beats"] = bs
}

func TestManyMoreBeatsThanScenesPassWithAWarning(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	var fetched []float64
	for _, sc := range []string{"1", "2", "3"} {
		for _, fr := range testkit.JSON[framesOut](e, "frames", film, sc).Frames {
			fetched = append(fetched, fr.Seconds)
		}
	}
	// FilmCuts has 3 scenes: 7 beats is within 2.5 per scene, 8 is not.
	for _, tc := range []struct {
		beats int
		warn  bool
	}{{7, false}, {8, true}} {
		t.Run(strconv.Itoa(tc.beats), func(t *testing.T) {
			evenBeats(d, tc.beats, p.Video.DurationSeconds)
			// 6/7 s and 0.75 s steps don't land on frames of a 25 fps film:
			// cite the first fetched still inside each beat instead.
			for _, b := range beats(d) {
				s := b.(map[string]any)["startSeconds"].(float64)
				i := slices.IndexFunc(fetched, func(x float64) bool { return x >= s-1e-9 })
				b.(map[string]any)["at"] = []any{fetched[i]}
			}
			writeDraft(t, p, d)
			var v warnedOut
			e.MustRun("validate", film).Decode(t, &v)
			if !v.Valid {
				t.Fatalf("validate %+v: want a pass", v)
			}
			if v.Warnings == nil {
				t.Fatalf("warnings should always be a list")
			}
			ws := warningsAt(t, e, film, p, d, "breakdown.beats")
			if !tc.warn {
				if len(ws) != 0 {
					t.Errorf("warnings %+v, want none", ws)
				}
				return
			}
			if len(ws) != 1 {
				t.Fatalf("warnings %+v, want one", ws)
			}
			w := ws[0]
			for _, word := range []string{"8 beats", "3 scenes", "merge", "shot"} {
				if w.Path != "breakdown.beats" || !strings.Contains(w.Message, word) {
					t.Errorf("warning %+v should sit at breakdown.beats and mention %q", w, word)
				}
			}
		})
	}
}

// validate's output leads with a one-line summary (valid or not, how many
// errors and warnings), then the errors, then the warnings, on stderr and in
// the JSON's key order, so output cut short still shows the errors. A failing
// draft that removes the breakdown.json of an earlier pass says so; a first
// failure says nothing of one.
func TestValidateSummarisesThenListsErrorsBeforeWarnings(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	writeDraft(t, p, d)
	pass := e.MustRun("validate", film)
	if lines := strings.Split(pass.Stderr, "\n"); !strings.Contains(lines[0], "valid") || !strings.Contains(lines[0], "0 errors") {
		t.Errorf("a pass: first stderr line %q, want the summary", lines[0])
	}
	checked := filepath.Join(p.Folder, "breakdown.json")
	if _, err := os.Stat(checked); err != nil {
		t.Fatalf("a pass must write breakdown.json: %v", err)
	}
	beatAt(d, 0)["purpose"] = "intro"                                                                                         // an error
	beatAt(d, 1)["onScreenText"] = "BLUE; Resistance to change is the enemy of intimate, meaningful, and lasting design work" // a warning
	writeDraft(t, p, d)
	r := e.Run("validate", film)
	if r.Code != 1 {
		t.Fatalf("exit %d, want 1:\n%s", r.Code, r.Stderr)
	}
	var v warnedOut
	r.Decode(t, &v)
	want := fmt.Sprintf("1 error, %d warnings", len(v.Warnings))
	lines := strings.Split(r.Stderr, "\n")
	if len(v.Warnings) < 1 || !strings.Contains(lines[0], "not valid") || !strings.Contains(lines[0], want) {
		t.Errorf("first stderr line %q, want the summary: not valid, %s", lines[0], want)
	}
	errAt := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "breakdown.beats[0].purpose") })
	warnAt := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "breakdown.beats[1].onScreenText") })
	if errAt < 0 || warnAt < 0 || errAt > warnAt {
		t.Errorf("stderr should list the error (line %d) before the warning (line %d):\n%s", errAt, warnAt, r.Stderr)
	}
	keys := []string{`"valid"`, `"summary"`, `"errors"`, `"warnings"`}
	for i := 1; i < len(keys); i++ {
		if a, b := strings.Index(r.Stdout, keys[i-1]), strings.Index(r.Stdout, keys[i]); a < 0 || b < 0 || a > b {
			t.Errorf("JSON keys out of order: %s at %d, %s at %d:\n%s", keys[i-1], a, keys[i], b, r.Stdout)
		}
	}
	const removed = "breakdown.json from the last pass was removed"
	if !strings.Contains(r.Stderr, removed) || !strings.Contains(r.Stdout, removed) {
		t.Errorf("a failure after a pass should say %q:\nstdout: %s\nstderr: %s", removed, r.Stdout, r.Stderr)
	}
	if _, err := os.Stat(checked); err == nil {
		t.Errorf("the earlier checked breakdown should be removed")
	}
	again := e.Run("validate", film)
	if strings.Contains(again.Stderr, removed) || strings.Contains(again.Stdout, removed) {
		t.Errorf("with no breakdown.json to remove, nothing should be said of one:\n%s", again.Stderr)
	}
}

func TestChangingTheDraftAfterAPassUnchecksIt(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	writeDraft(t, p, d)
	v := testkit.JSON[validateOut](e, "validate", film)

	beatAt(d, 0)["purpose"] = "intro"
	writeDraft(t, p, d)
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(p.Draft, later, later); err != nil {
		t.Fatal(err)
	}
	if s := scenesOf(t, e, film); len(s.Scenes[0].Beats) != 0 {
		t.Errorf("scenes should not show beats of a stale check: %+v", s.Scenes[0].Beats)
	}
	again := prepare(t, e, film)
	if again.State != "needs-writing" {
		t.Errorf("breakdown after the draft changed: state %q, want needs-writing", again.State)
	}
	if _, err := os.Stat(v.Checked); err == nil {
		t.Errorf("the stale checked breakdown should be gone")
	}
	wantProblem(t, invalid(t, e, film), "breakdown.beats[0].purpose", "intro")
}
