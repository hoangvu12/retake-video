package e2e

import (
	"cmp"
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
	Stills     []stillOut     `json:"stills"`
	Beats      []any          `json:"beats"`
}

type transitionOut struct {
	Kind string  `json:"kind"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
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
			for _, s := range slices.Concat(f.Fades, f.Whips, f.Pushes) {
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
// transition) and over what span: from where the change begins to where
// the new picture settles, the scene's start.
func TestEachSceneNamesItsTransitionKindAndSpan(t *testing.T) {
	for _, tc := range []struct {
		f     testkit.Film
		scene int
		want  transitionOut
	}{
		{testkit.FilmCuts, 2, transitionOut{"cut", 2, 2}},
		{testkit.FilmFade, 2, transitionOut{"crossfade", 2.5, 3.5}},
		{testkit.FilmDip, 2, transitionOut{"dissolve", 2, 3.2}},
		{testkit.FilmWhip, 2, transitionOut{"whip", 3, 3.3}},
		{testkit.FilmPush, 2, transitionOut{"push", 3, 3.5}},
		{testkit.FilmToBlack, 3, transitionOut{"cut", 4, 4}},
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
				t.Errorf("scene %d (start %.3f) transition %+v, want %+v (from within 0.2 s, to at the start)", sc.Index, sc.Start, got, tc.want)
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
// span, and the sampled still in the middle of the change to cite for it.
func TestTheTaskFilesSceneTableGivesEachTransitionAndItsMidChangeStill(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmFade, testkit.FilmCuts} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), f.Path(t))
			task := readTask(t, p)
			if !strings.Contains(task, "| scene | start | end | comes in by | from | to | mid-change still |") {
				t.Fatalf("task file's scene table lacks the transition columns:\n%s", task)
			}
			if row := fmt.Sprintf("| 1 | 0.000 | %.3f | start | | | |", p.Scenes[0].End); !strings.Contains(task, row) {
				t.Errorf("task file lacks the first scene's row %q", row)
			}
			for _, sc := range p.Scenes[1:] {
				tr := sc.Transition
				var rows []string
				for _, fr := range p.Frames {
					if tr.Kind != "cut" && fr.Seconds > tr.From && fr.Seconds < tr.To {
						rows = append(rows, fmt.Sprintf("| %d | %.3f | %.3f | %s | %.3f | %.3f | %.3f |", sc.Index, sc.Start, sc.End, tr.Kind, tr.From, tr.To, fr.Seconds))
					}
				}
				if tr.Kind == "cut" {
					rows = []string{fmt.Sprintf("| %d | %.3f | %.3f | cut | %.3f | %.3f | none |", sc.Index, sc.Start, sc.End, tr.From, tr.To)}
				}
				if !slices.ContainsFunc(rows, func(r string) bool { return strings.Contains(task, r) }) {
					t.Errorf("task file lacks scene %d's row, one of %q:\n%s", sc.Index, rows, task)
				}
			}
		})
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
