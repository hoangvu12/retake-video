package e2e

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type sceneOut struct {
	Index      int            `json:"index"`
	Start      float64        `json:"start"`
	End        float64        `json:"end"`
	Seconds    float64        `json:"seconds"`
	OpensWith  string         `json:"opensWith"`
	Transition *transitionOut `json:"transition"`
	Camera     []cameraOut    `json:"camera"`
	Stills     []stillOut     `json:"stills"`
	Beats      []any          `json:"beats"`
}

type transitionOut struct {
	Kind       string  `json:"kind"`
	From       float64 `json:"from"`
	To         float64 `json:"to"`
	Confidence float64 `json:"confidence"`
	Evidence   string  `json:"evidence"`
	// Still is the time of the frame the evidence names (the plain ground, the
	// peak blur, the blend), 0 for a cut.
	Still float64 `json:"still"`
}

type cameraOut struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Move   string  `json:"move"`
	Amount float64 `json:"amount"`
	Factor float64 `json:"factor"`
	Note   string  `json:"note"`
}

// moveAt is the camera move listed at t seconds.
func moveAt(cam []cameraOut, t float64) cameraOut {
	for _, c := range cam {
		if t >= c.From && t < c.To {
			return c
		}
	}
	return cameraOut{}
}

type stillOut struct {
	Time float64 `json:"time"`
	URL  string  `json:"url"`
}

type scenesOut struct {
	Key struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"key"`
	Video struct {
		URL             string  `json:"url"`
		DurationSeconds float64 `json:"durationSeconds"`
	} `json:"video"`
	Folder     string     `json:"folder"`
	SceneCount int        `json:"sceneCount"`
	Scenes     []sceneOut `json:"scenes"`
	Method     string     `json:"method"`
}

func scenesOf(t *testing.T, e *testkit.Env, path string) scenesOut {
	t.Helper()
	return testkit.JSON[scenesOut](e, "scenes", path)
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol+1e-9 }

func TestScenesStartAtTheCutsOfTheCutFixture(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts
	s := scenesOf(t, e, f.Path(t))
	want := []float64{0, 2, 4}
	if s.SceneCount != len(want) || len(s.Scenes) != len(want) {
		t.Fatalf("got %d scenes %+v, want starts %v", s.SceneCount, s.Scenes, want)
	}
	for i, sc := range s.Scenes {
		if sc.Index != i+1 || !near(sc.Start, want[i], f.Frame()) {
			t.Errorf("scene %d: %+v, want index %d starting at %.2f", i, sc, i+1, want[i])
		}
		opens := "cut"
		if i == 0 {
			opens = "start"
		}
		if sc.OpensWith != opens {
			t.Errorf("scene %d opens with %q, want %q", sc.Index, sc.OpensWith, opens)
		}
	}
	last := s.Scenes[len(s.Scenes)-1]
	if !near(last.End, f.Duration, f.Frame()) || !near(last.Seconds, last.End-last.Start, 0.006) {
		t.Errorf("last scene %+v should end at %.2f", last, f.Duration)
	}
	if last.Stills == nil || last.Beats == nil {
		t.Errorf("stills and beats should be empty arrays, not null: %+v", last)
	}
}

func TestEveryFixtureSplitsExactlyAtItsSceneChanges(t *testing.T) {
	for _, f := range testkit.Films() {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			type start struct {
				t     float64
				opens string
			}
			want := []start{{0, "start"}}
			for _, c := range append(append([]float64(nil), f.Cuts...), f.Blackouts...) {
				want = append(want, start{c, "cut"})
			}
			for _, s := range slices.Concat(f.Fades, f.Whips, f.Slides, f.Wipes, f.Pushes, f.Pulls, f.Scales) {
				want = append(want, start{s.To, "transition"})
			}
			slices.SortFunc(want, func(a, b start) int { return cmp.Compare(a.t, b.t) })
			s := scenesOf(t, testkit.New(t), f.Path(t))
			if len(s.Scenes) != len(want) {
				t.Fatalf("scenes %+v, want starts %v", s.Scenes, want)
			}
			for i, sc := range s.Scenes {
				if !near(sc.Start, want[i].t, f.Frame()) || sc.OpensWith != want[i].opens {
					t.Errorf("scene %d starts %.3f (%s), want %.2f (%s)", sc.Index, sc.Start, sc.OpensWith, want[i].t, want[i].opens)
				}
			}
		})
	}
}

// Every scene after the first says how it comes in (the kind of
// transition, judged by evidence) and over what span: from where the change
// begins to where the new picture settles, the scene's start. Each kind
// carries a confidence and the evidence for it.
func TestEachSceneNamesItsTransitionKindAndSpan(t *testing.T) {
	for _, tc := range []struct {
		f     testkit.Film
		scene int
		want  transitionOut
	}{
		{f: testkit.FilmCuts, scene: 2, want: transitionOut{Kind: "cut", From: 2, To: 2}},
		{f: testkit.FilmFade, scene: 2, want: transitionOut{Kind: "crossfade", From: 2.5, To: 3.5}},
		{f: testkit.FilmDip, scene: 2, want: transitionOut{Kind: "dissolve", From: 2, To: 3.2}},
		{f: testkit.FilmWhip, scene: 2, want: transitionOut{Kind: "whip", From: 3, To: 3.3}},
		{f: testkit.FilmSlide, scene: 2, want: transitionOut{Kind: "slide", From: 3, To: 3.3}},
		{f: testkit.FilmPush, scene: 2, want: transitionOut{Kind: "push", From: 3, To: 3.5}},
		{f: testkit.FilmPull, scene: 2, want: transitionOut{Kind: "pull", From: 3, To: 3.5}},
		// Part of the frame changes scale while the rest holds: a window
		// shrinks away and the next grows from a corner.
		{f: testkit.FilmScale, scene: 2, want: transitionOut{Kind: "scale", From: 2.5, To: 3.2, Evidence: "right"}},
		// Its cut changes too little of the frame for a cut on its own; it
		// is found inside the move, and its evidence says so.
		{f: testkit.FilmCutInMove, scene: 2, want: transitionOut{Kind: "cut", From: 3.2, To: 3.2, Evidence: "inside a move"}},
		{f: testkit.FilmToBlack, scene: 3, want: transitionOut{Kind: "cut", From: 4, To: 4}},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			s := scenesOf(t, testkit.New(t), tc.f.Path(t))
			if s.Scenes[0].Transition != nil {
				t.Errorf("the first scene has a transition %+v, want null", s.Scenes[0].Transition)
			}
			if len(s.Scenes) < tc.scene {
				t.Fatalf("scenes %+v, want scene %d", s.Scenes, tc.scene)
			}
			sc := s.Scenes[tc.scene-1]
			got := sc.Transition
			fr := tc.f.Frame()
			if got == nil || got.Kind != tc.want.Kind || !near(got.From, tc.want.From, 0.2) || !near(got.To, tc.want.To, fr) || got.To != sc.Start {
				t.Fatalf("scene %d (start %.3f) transition %+v, want %+v (from within 0.2 s, to at the start)", sc.Index, sc.Start, got, tc.want)
			}
			if !strings.Contains(got.Evidence, tc.want.Evidence) {
				t.Errorf("scene %d's evidence %q, want it to say %q", sc.Index, got.Evidence, tc.want.Evidence)
			}
			if got.Confidence < 0.6 || got.Confidence > 1 || got.Evidence == "" {
				t.Errorf("scene %d's %s has confidence %.2f and evidence %q; want a well-supported kind (0.6 to 1) with its evidence", sc.Index, got.Kind, got.Confidence, got.Evidence)
			}
		})
	}
}

// A still always falls inside every transition longer than a few frames, so
// what it passes through (a plain ground, a blur) is seen.
func TestAStillIsSampledInsideEveryTransition(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmFade, testkit.FilmDip, testkit.FilmWhip, testkit.FilmPush} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			e := testkit.New(t)
			p := prepare(t, e, f.Path(t))
			for _, sc := range p.Scenes[1:] {
				tr := sc.Transition
				if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return fr.Seconds > tr.From && fr.Seconds < tr.To }) {
					t.Errorf("no sampled frame inside the %s %.3f-%.3f; frames %v", tr.Kind, tr.From, tr.To, p.Frames)
				}
			}
		})
	}
}

// The task file's scene table says how each scene comes in: the kind, the
// span, the sampled still in the middle of the change to cite for it, and
// how sure the kind is, with its evidence.
func TestTheTaskFilesSceneTableGivesEachTransitionAndItsMidChangeStill(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmFade, testkit.FilmCuts} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), f.Path(t))
			task := readTask(t, p)
			if !strings.Contains(task, "| scene | start | end | comes in by | from | to | mid-change still | confidence | evidence |") {
				t.Fatalf("task file's scene table lacks the transition columns:\n%s", task)
			}
			if row := fmt.Sprintf("| 1 | 0.000 | %.3f | start | | | | | |", p.Scenes[0].End); !strings.Contains(task, row) {
				t.Errorf("task file lacks the first scene's row %q", row)
			}
			for _, sc := range p.Scenes[1:] {
				tr := sc.Transition
				var rows []string
				for _, fr := range p.Frames {
					if tr.Kind != "cut" && fr.Seconds > tr.From && fr.Seconds < tr.To {
						rows = append(rows, fmt.Sprintf("| %d | %.3f | %.3f | %s | %.3f | %.3f | %.3f | %.2f | %s |", sc.Index, sc.Start, sc.End, tr.Kind, tr.From, tr.To, fr.Seconds, tr.Confidence, tr.Evidence))
					}
				}
				if tr.Kind == "cut" {
					rows = []string{fmt.Sprintf("| %d | %.3f | %.3f | cut | %.3f | %.3f | none | %.2f | %s |", sc.Index, sc.Start, sc.End, tr.From, tr.To, tr.Confidence, tr.Evidence)}
				}
				if !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(task, r) }) {
					t.Errorf("task file lacks scene %d's row, one of %q:\n%s", sc.Index, rows, task)
				}
			}
		})
	}
}

// A cut has no mid-change still: the JSON gives its still as null, as the
// task file's table gives none.
func TestACutsStillIsNullInTheJSON(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	for _, args := range [][]string{{"breakdown", film, "--full"}, {"scenes", film}} {
		out := e.MustRun(args...).Stdout
		var res struct {
			Scenes []struct {
				Transition map[string]any `json:"transition"`
			} `json:"scenes"`
		}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if len(res.Scenes) < 2 {
			t.Fatalf("%v: scenes %+v, want the cuts", args, res.Scenes)
		}
		for _, sc := range res.Scenes[1:] {
			if still, ok := sc.Transition["still"]; sc.Transition["kind"] == "cut" && (!ok || still != nil) {
				t.Errorf("%v: a cut's transition %v, want still null", args, sc.Transition)
			}
		}
	}
}

func TestALocalFileIsAnalysedInPlaceAndItsMeasurementsAreCached(t *testing.T) {
	e := testkit.New(t)
	src := filepath.Join(t.TempDir(), "My Film.mp4")
	b, err := os.ReadFile(testkit.FilmCuts.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, b, 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.Stat(src)

	r := e.MustRun("scenes", src)
	var first scenesOut
	r.Decode(t, &first)
	if first.Key.Kind != "local-file" || !strings.HasPrefix(first.Key.ID, "my-film-") || first.Video.URL != src {
		t.Errorf("key %+v video %+v, want a local-file id from the name and the file itself", first.Key, first.Video)
	}
	if filepath.Dir(first.Folder) != e.Work {
		t.Errorf("film folder %s is not under the work folder %s", first.Folder, e.Work)
	}
	if !strings.Contains(r.Stderr, "measured") || first.Method == "" {
		t.Errorf("first run should measure, stderr:\n%s", r.Stderr)
	}
	entries, _ := os.ReadDir(first.Folder)
	for _, en := range entries {
		if strings.HasSuffix(en.Name(), ".mp4") {
			t.Errorf("film folder holds a copy of the film: %s", en.Name())
		}
	}
	if after, _ := os.Stat(src); !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Errorf("source was modified")
	}

	r = e.MustRun("scenes", src)
	var second scenesOut
	r.Decode(t, &second)
	if !strings.Contains(r.Stderr, "cached") || second.Folder != first.Folder || second.SceneCount != first.SceneCount {
		t.Errorf("second run should reuse the cache in the same folder, stderr:\n%s", r.Stderr)
	}

	// A changed source is measured again.
	later := before.ModTime().Add(time.Minute)
	if err := os.Chtimes(src, later, later); err != nil {
		t.Fatal(err)
	}
	r = e.MustRun("scenes", src)
	if !strings.Contains(r.Stderr, "measured") {
		t.Errorf("touched source should be re-measured, stderr:\n%s", r.Stderr)
	}
}

func TestScenesListTheirSampledStillsOnceTheFilmIsPrepared(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts
	for _, sc := range scenesOf(t, e, f.Path(t)).Scenes {
		if len(sc.Stills) != 0 {
			t.Errorf("scene %d lists stills %v before the film was prepared", sc.Index, sc.Stills)
		}
	}
	p := prepare(t, e, f.Path(t))
	after := scenesOf(t, e, f.Path(t))
	if len(after.Scenes) != len(p.Scenes) {
		t.Fatalf("%d scenes, prepare listed %d", len(after.Scenes), len(p.Scenes))
	}
	total := 0
	for i, sc := range after.Scenes {
		if len(sc.Stills) == 0 || !slices.Equal(sc.Stills, p.Scenes[i].Stills) {
			t.Errorf("scene %d stills %v, prepare listed %v", sc.Index, sc.Stills, p.Scenes[i].Stills)
		}
		for _, s := range sc.Stills {
			if _, err := os.Stat(s.URL); err != nil {
				t.Errorf("scene %d still: %v", sc.Index, err)
			}
		}
		total += len(sc.Stills)
	}
	if total != len(p.Frames) {
		t.Errorf("scenes list %d stills, %d frames were sampled", total, len(p.Frames))
	}
}

func TestScenesOfAMissingFileFails(t *testing.T) {
	e := testkit.New(t)
	r := e.Run("scenes", filepath.Join(t.TempDir(), "nope.mp4"))
	var out struct{ Error string }
	r.Decode(t, &out)
	if r.Code != 1 || !strings.Contains(out.Error, "nope.mp4") {
		t.Fatalf("exit %d, error %q", r.Code, out.Error)
	}
}

func TestATitleAppearingMidSceneIsNotAScene(t *testing.T) {
	e := testkit.New(t)
	s := scenesOf(t, e, testkit.FilmOverlay.Path(t))
	if s.SceneCount != 1 {
		t.Fatalf("overlay film has %d scenes %+v, want 1", s.SceneCount, s.Scenes)
	}
}

func TestASubHalfSecondFlashIsFolded(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmFlash
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 || !near(s.Scenes[1].Start, f.Cuts[0], f.Frame()) || s.Scenes[1].OpensWith != "cut" {
		t.Fatalf("flash film scenes %+v, want two with the cut at %.2f", s.Scenes, f.Cuts[0])
	}
}

func TestAFadeIsOneTransition(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmFade
	fade := f.Fades[0]
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 {
		t.Fatalf("fade film scenes %+v, want two", s.Scenes)
	}
	b := s.Scenes[1]
	if b.OpensWith != "transition" {
		t.Errorf("fade boundary opens with %q, want transition", b.OpensWith)
	}
	// The boundary sits where the new picture settles: the end of the fade.
	if !near(b.Start, fade.To, f.Frame()) {
		t.Errorf("fade boundary at %.3f, want where it settles, %.2f", b.Start, fade.To)
	}
}

func TestAWhipIsOneTransitionWhereTheNewPictureSettles(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmWhip
	whip := f.Whips[0]
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 {
		t.Fatalf("whip film scenes %+v, want two", s.Scenes)
	}
	if b := s.Scenes[1]; b.OpensWith != "transition" || !near(b.Start, whip.To, f.Frame()) {
		t.Errorf("whip boundary %+v, want a transition at %.2f", b, whip.To)
	}
}

// A whip from a still shot onto one that keeps moving has settled when the
// change drops to the new shot's own motion, not to the stillness it left.
func TestAWhipOntoAMovingShotSettlesWhereItLands(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmWhipIntoMove
	whip := f.Whips[0]
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 {
		t.Fatalf("whip-into-move scenes %+v, want two", s.Scenes)
	}
	if b := s.Scenes[1]; b.OpensWith != "transition" || !near(b.Start, whip.To, f.Frame()) {
		t.Errorf("whip boundary %+v, want a transition at %.2f", b, whip.To)
	}
}

// The last small thing on screen going away into held black is a scene
// change, though it changes too little of the frame to look like a cut.
func TestGoingToBlackIsACut(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmToBlack
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 3 {
		t.Fatalf("to-black scenes %+v, want three", s.Scenes)
	}
	if b := s.Scenes[2]; b.OpensWith != "cut" || !near(b.Start, f.Blackouts[0], f.Frame()) {
		t.Errorf("blackout boundary %+v, want a cut at %.2f", b, f.Blackouts[0])
	}
}

// A camera that pans, pushes in and changes speed over one picture never
// leaves it: however fast it moves, the film is one scene.
func TestCameraMovesOverOnePictureAreOneScene(t *testing.T) {
	e := testkit.New(t)
	s := scenesOf(t, e, testkit.FilmPan.Path(t))
	if s.SceneCount != 1 {
		t.Fatalf("pan film has %d scenes %+v, want 1", s.SceneCount, s.Scenes)
	}
}

// Each scene lists the camera's measured motion as stretches that cover it
// end to end: holding, panning, tilting, pushing in, pulling out or
// drifting, each with how far it went.
func TestEachSceneListsTheCamerasMotionAsStretches(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		f     testkit.Film
		scene int
		at    map[float64][]string // a time in the scene: the moves that may be listed there
	}{
		// Holds to 1 s, pans right fast 1-1.6 s, holds to 2.5 s, pushes in
		// while drifting to 4.5 s.
		{testkit.FilmPan, 1, map[float64][]string{0.5: {"hold"}, 1.3: {"pan-right"}, 2.1: {"hold"}, 3.8: {"push-in", "drift"}}},
		{testkit.FilmStatic, 2, map[float64][]string{2: {"hold"}, 4: {"hold"}, 6: {"hold"}}},
		{testkit.FilmPull, 1, map[float64][]string{1.5: {"hold"}, 3.2: {"pull-out"}}},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			s := scenesOf(t, testkit.New(t), tc.f.Path(t))
			sc := s.Scenes[tc.scene-1]
			cam := sc.Camera
			if len(cam) == 0 || cam[0].From != sc.Start || cam[len(cam)-1].To != sc.End {
				t.Fatalf("scene %d (%.3f-%.3f) camera %+v, want stretches from its start to its end", sc.Index, sc.Start, sc.End, cam)
			}
			for i := 1; i < len(cam); i++ {
				if cam[i].From != cam[i-1].To || cam[i].Move == cam[i-1].Move {
					t.Errorf("camera stretches %d and %d %+v %+v should meet and differ", i-1, i, cam[i-1], cam[i])
				}
			}
			for at, want := range tc.at {
				got := moveAt(cam, at)
				if !slices.Contains(want, got.Move) {
					t.Errorf("at %.1f s the camera %+v, want one of %v (all %+v)", at, got, want, cam)
				}
				if got.Move != "hold" && got.Amount <= 0 || got.Move == "hold" && got.Amount != 0 {
					t.Errorf("at %.1f s %+v: a move goes some way (amount over 0), a hold none", at, got)
				}
			}
		})
	}
}

// Prepare lists each scene's camera motion, in its full and compact output
// and as a table in the task file, so a breakdown can cite it.
func TestPrepareAndTheTaskFileListTheCamerasMotion(t *testing.T) {
	t.Parallel()
	e := testkit.New(t)
	f := testkit.FilmPan
	p := prepare(t, e, f.Path(t))
	cam := p.Scenes[0].Camera
	if len(cam) < 3 {
		t.Fatalf("pan film camera %+v, want its holds and moves", cam)
	}
	task := readTask(t, p)
	if !strings.Contains(task, "| scene | from | to | camera | amount |") {
		t.Fatalf("task file lacks the camera table:\n%s", task)
	}
	for _, c := range cam {
		size := fmt.Sprintf("%.1f", c.Amount)
		switch {
		case c.Factor > 0: // a push or pull: its factor
			size = fmt.Sprintf("%.2f×", c.Factor)
		case strings.HasPrefix(c.Move, "tilt"): // a shift, on the side it is measured on
			size += " % of the height"
		case c.Move != "hold" && c.Move != "unclear":
			size += " % of the width"
		}
		if row := fmt.Sprintf("| 1 | %.3f | %.3f | %s | %s |", c.From, c.To, c.Move, size); !strings.Contains(task, row) {
			t.Errorf("task file lacks the camera row %q", row)
		}
	}
	compact := testkit.JSON[struct {
		Scenes []struct {
			Camera []cameraOut `json:"camera"`
		} `json:"scenes"`
	}](e, "breakdown", f.Path(t))
	if len(compact.Scenes) != 1 || !slices.Equal(compact.Scenes[0].Camera, cam) {
		t.Errorf("compact output camera %+v, want %+v", compact.Scenes, cam)
	}
}

// Fading out to a plain ground and in to a new picture is one transition,
// where the new picture settles; the ground between is not a scene.
func TestADipThroughAPlainGroundIsOneTransition(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmDip
	dip := f.Fades[0]
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 {
		t.Fatalf("dip film scenes %+v, want two", s.Scenes)
	}
	if b := s.Scenes[1]; b.OpensWith != "transition" || !near(b.Start, dip.To, f.Frame()) {
		t.Errorf("dip boundary %+v, want a transition at %.2f", b, dip.To)
	}
}

// Two whips with a picture held under half a second between them are one
// transition, settled where the second lands.
func TestChainedWhipsAreOneTransition(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmWhipChain
	whip := f.Whips[0]
	s := scenesOf(t, e, f.Path(t))
	if s.SceneCount != 2 {
		t.Fatalf("whip-chain scenes %+v, want two", s.Scenes)
	}
	if b := s.Scenes[1]; b.OpensWith != "transition" || !near(b.Start, whip.To, f.Frame()) {
		t.Errorf("chained whip boundary %+v, want a transition at %.2f", b, whip.To)
	}
}

// scenes says "ready" when the scenes are measured, not when a breakdown
// is: on a film never prepared nor broken down, a note says why its scenes
// list no stills or beats yet, and what gives them.
func TestScenesSaysWhyItListsNoStillsOrBeatsYet(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	r := e.MustRun("scenes", film)
	for _, w := range []string{"no stills", "no beats", "retake-video breakdown"} {
		if !strings.Contains(r.Stderr, w) {
			t.Errorf("scenes on an unprepared film: stderr %q should say %q", r.Stderr, w)
		}
	}
	prepare(t, e, film)
	if r := e.MustRun("scenes", film); strings.Contains(r.Stderr, "no stills") {
		t.Errorf("scenes on a prepared film still says it lists no stills: %q", r.Stderr)
	}
}
