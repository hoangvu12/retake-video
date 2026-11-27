package e2e

import (
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type sampledFrame struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

type unseenOut struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Scenes []int   `json:"scenes"`
}

type prepareOut struct {
	Key struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"key"`
	State string `json:"state"`
	Video struct {
		DurationSeconds float64 `json:"durationSeconds"`
		Width           int     `json:"width"`
		Height          int     `json:"height"`
	} `json:"video"`
	Folder         string         `json:"folder"`
	Task           string         `json:"task"`
	Draft          string         `json:"draft"`
	Sampled        string         `json:"sampled"`
	SummaryOpening string         `json:"summaryOpening"`
	SampledFrames  int            `json:"sampledFrames"`
	Frames         []sampledFrame `json:"frames"`
	Unseen         []unseenOut    `json:"unseen"`
	Scenes         []sceneOut     `json:"scenes"`
	Sound          any            `json:"sound"`
	Next           []string       `json:"next"`
}

func prepare(t *testing.T, e *testkit.Env, path string) prepareOut {
	t.Helper()
	return testkit.JSON[prepareOut](e, "breakdown", path)
}

func readTask(t *testing.T, p prepareOut) string {
	t.Helper()
	b, err := os.ReadFile(p.Task)
	if err != nil {
		t.Fatalf("task file: %v", err)
	}
	return string(b)
}

// checkSampling asserts the sampling rules that hold on every film: frames in
// time order, at least 0.4 s apart, one at every scene start, 960 px JPEGs
// in the film folder.
func checkSampling(t *testing.T, f testkit.Film, p prepareOut) {
	t.Helper()
	if p.State != "needs-writing" {
		t.Fatalf("state %q, want needs-writing", p.State)
	}
	if p.SampledFrames != len(p.Frames) || len(p.Frames) == 0 {
		t.Fatalf("sampledFrames %d, frames %d", p.SampledFrames, len(p.Frames))
	}
	for i, fr := range p.Frames {
		if i > 0 && fr.Seconds-p.Frames[i-1].Seconds < 0.4-1e-9 {
			t.Errorf("frames at %.3f and %.3f are closer than 0.4 s", p.Frames[i-1].Seconds, fr.Seconds)
		}
		if fr.Seconds < 0 || fr.Seconds > f.Duration {
			t.Errorf("frame at %.3f is outside the film", fr.Seconds)
		}
	}
	for _, sc := range p.Scenes {
		if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return near(fr.Seconds, sc.Start, f.Frame()) }) {
			t.Errorf("scene %d starts at %.3f with no sampled frame there; frames %v", sc.Index, sc.Start, p.Frames)
		}
	}
	for _, fr := range []sampledFrame{p.Frames[0], p.Frames[len(p.Frames)-1]} {
		file, err := os.Open(fr.Path)
		if err != nil {
			t.Fatalf("frame %.3f: %v", fr.Seconds, err)
		}
		cfg, err := jpeg.DecodeConfig(file)
		file.Close()
		if err != nil || cfg.Width != 960 {
			t.Errorf("frame %s: %v, width %d, want a 960 px JPEG", fr.Path, err, cfg.Width)
		}
		if !strings.HasPrefix(fr.Path, p.Folder) {
			t.Errorf("frame %s is not in the film folder %s", fr.Path, p.Folder)
		}
	}
}

func TestBreakdownOfAnUnwrittenFilmPreparesIt(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	if len(p.Scenes) != 3 {
		t.Fatalf("scenes %+v, want 3", p.Scenes)
	}
	// The two still scenes need one frame each: a held picture shown twice
	// shows nothing new.
	if len(p.Frames) > 8 || len(p.Scenes[1].Stills) != 1 || len(p.Scenes[2].Stills) != 1 {
		t.Errorf("%d frames, scenes %+v: want at most 8, one in each still scene", len(p.Frames), p.Scenes)
	}
	if len(p.Unseen) != 0 {
		t.Errorf("unseen %+v, want none", p.Unseen)
	}
	if filepath.Dir(p.Task) != p.Folder || filepath.Dir(p.Draft) != p.Folder || filepath.Dir(p.Sampled) != p.Folder {
		t.Errorf("task %s, draft %s and sampled %s should be in the film folder %s", p.Task, p.Draft, p.Sampled, p.Folder)
	}
	if _, err := os.Stat(p.Draft); err == nil {
		t.Errorf("prepare should not write the draft")
	}

	want := "6.0 s, 16:9, 3 scenes, a change every 2.0 s."
	if p.SummaryOpening != want {
		t.Errorf("summary opening %q, want %q", p.SummaryOpening, want)
	}
	task := readTask(t, p)
	for _, s := range []string{want, p.Draft, "retake-video validate", `"startSeconds"`, `"acts"`, `"model"`} {
		if !strings.Contains(task, s) {
			t.Errorf("task file lacks %q", s)
		}
	}
	for _, fr := range p.Frames {
		if !strings.Contains(task, fr.Path) {
			t.Errorf("task file lacks frame %s", fr.Path)
		}
	}
	if len(p.Next) == 0 || !strings.Contains(strings.Join(p.Next, "\n"), "validate") {
		t.Errorf("next steps %v should say to validate", p.Next)
	}

	var sampled struct {
		Frames []sampledFrame `json:"frames"`
		Unseen []unseenOut    `json:"unseen"`
	}
	b, err := os.ReadFile(p.Sampled)
	if err != nil {
		t.Fatal(err)
	}
	r := testkit.Result{Stdout: string(b)}
	r.Decode(t, &sampled)
	if len(sampled.Frames) != len(p.Frames) {
		t.Errorf("sampled.json lists %d frames, output %d", len(sampled.Frames), len(p.Frames))
	}
}

// Type sizes are measured on the stills, so the task file says how big they
// are, next to the source's size.
func TestTheTaskFileStatesTheStillSizeAndTheSourceSize(t *testing.T) {
	e := testkit.New(t)
	for _, f := range []testkit.Film{testkit.FilmCuts, testkit.FilmSquare} {
		t.Run(f.Name, func(t *testing.T) {
			p := prepare(t, e, f.Path(t))
			file, err := os.Open(p.Frames[0].Path)
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := jpeg.DecodeConfig(file)
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Width != 960 {
				t.Fatalf("still is %d px wide, want 960", cfg.Width)
			}
			task := readTask(t, p)
			still := fmt.Sprintf("%d×%d", cfg.Width, cfg.Height)
			source := fmt.Sprintf("%d×%d", p.Video.Width, p.Video.Height)
			for _, s := range []string{"Stills: " + still, "Frame: " + source, "share of the still's height"} {
				if !strings.Contains(task, s) {
					t.Errorf("task file lacks %q", s)
				}
			}
		})
	}
}

// The next steps name the scenes to look closer at before writing: every
// scene with an unseen stretch, plus the first and last, in the prepare
// output and the task file alike.
func TestTheNextStepsNameTheScenesToRunFramesOn(t *testing.T) {
	e := testkit.New(t)
	for _, tc := range []struct {
		f         testkit.Film
		want, not []int
	}{
		{testkit.FilmCuts, []int{1, 3}, []int{2}},     // no unseen stretch
		{testkit.FilmStatic, []int{1, 2, 3}, []int{}}, // unseen in scene 2
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			film := tc.f.Path(t)
			p := prepare(t, e, film)
			if n := len(p.Scenes); tc.want[len(tc.want)-1] != n {
				t.Fatalf("%d scenes %+v; the test expects the last to be %d", n, p.Scenes, tc.want[len(tc.want)-1])
			}
			next := strings.Join(p.Next, "\n")
			task := readTask(t, p)
			for _, s := range tc.want {
				cmd := fmt.Sprintf("retake-video frames %s %d", film, s)
				if !strings.Contains(next, cmd) || !strings.Contains(task, cmd) {
					t.Errorf("next steps and task file should both say %q:\n%s", cmd, next)
				}
			}
			for _, s := range tc.not {
				if cmd := fmt.Sprintf("retake-video frames %s %d,", film, s); strings.Contains(next, cmd) {
					t.Errorf("next steps should not say %q:\n%s", cmd, next)
				}
			}
			if !strings.Contains(next, "Verify") {
				t.Errorf("next steps should hold the verify step before validate:\n%s", next)
			}
		})
	}
}

func TestPreparingAgainReusesTheSampledFrames(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts
	first := prepare(t, e, f.Path(t))
	st, _ := os.Stat(first.Frames[1].Path)
	r := e.MustRun("breakdown", f.Path(t))
	var second prepareOut
	r.Decode(t, &second)
	if !slices.Equal(first.Frames, second.Frames) {
		t.Errorf("frames changed between runs: %v then %v", first.Frames, second.Frames)
	}
	if st2, _ := os.Stat(first.Frames[1].Path); !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("frames were extracted again; stderr:\n%s", r.Stderr)
	}
}

func TestBreakdownsRunningAtOnceOnOneFilmAllGetItsFrames(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmLong
	path := f.Path(t)
	results := make([]testkit.Result, 8)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = e.Run("breakdown", path)
		}()
	}
	wg.Wait()
	var first prepareOut
	for i, r := range results {
		if r.Code != 0 {
			t.Fatalf("breakdown %d: exit %d\nstdout: %s\nstderr: %s", i, r.Code, r.Stdout, r.Stderr)
		}
		var p prepareOut
		r.Decode(t, &p)
		if i == 0 {
			first = p
			checkSampling(t, f, p)
		} else if !slices.Equal(p.Frames, first.Frames) {
			t.Errorf("breakdown %d sampled %v, breakdown 0 %v", i, p.Frames, first.Frames)
		}
	}
	for _, fr := range first.Frames {
		file, err := os.Open(fr.Path)
		if err != nil {
			t.Errorf("frame %.3f: %v", fr.Seconds, err)
			continue
		}
		_, err = jpeg.DecodeConfig(file)
		file.Close()
		if err != nil {
			t.Errorf("frame %s is not a whole JPEG: %v", fr.Path, err)
		}
	}
	left, _ := filepath.Glob(filepath.Join(first.Folder, "*.tmp*"))
	more, _ := filepath.Glob(filepath.Join(first.Folder, "sampled", "*.tmp*"))
	locks, _ := filepath.Glob(filepath.Join(first.Folder, "*.lock"))
	if left = append(append(left, more...), locks...); len(left) > 0 {
		t.Errorf("temporary or lock files left behind: %v", left)
	}
}

func TestAStaticStretchIsUnseenWithItsScene(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmStatic
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	still := f.Static[0]
	if len(p.Unseen) != 1 {
		t.Fatalf("unseen %+v, want the static stretch %.1f-%.1f", p.Unseen, still.From, still.To)
	}
	u := p.Unseen[0]
	if !near(u.From, still.From, f.Frame()) || !near(u.To, still.To, f.Frame()) || !slices.Equal(u.Scenes, []int{2}) {
		t.Errorf("unseen %+v, want %.1f-%.1f in scene 2", u, still.From, still.To)
	}
	task := readTask(t, p)
	if !strings.Contains(task, fmt.Sprintf("| %.3f | %.3f | 2 |", u.From, u.To)) {
		t.Errorf("task file should list the unseen stretch:\n%s", task)
	}
}

func TestSmallTextAppearingOnAStillGroundIsSampled(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmTitleCard, testkit.FilmEndCard} {
		t.Run(f.Name, func(t *testing.T) {
			e := testkit.New(t)
			p := prepare(t, e, f.Path(t))
			checkSampling(t, f, p)
			for _, r := range f.Reveals {
				// The text shows until the next cut or the end.
				until := f.Duration
				for _, c := range f.Cuts {
					if c > r.To {
						until = min(until, c)
					}
				}
				if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool {
					return fr.Seconds >= r.To-f.Frame()/2 && fr.Seconds < until
				}) {
					t.Errorf("no sampled frame shows the text in at %.2f s (until %.2f s); frames %v", r.To, until, p.Frames)
				}
				// The frame showing it may be a little after it is in (the
				// sharpest nearby), but no unseen stretch runs on past that.
				for _, u := range p.Unseen {
					if u.From < r.To-1e-6 && u.To > r.To+0.25+1e-6 {
						t.Errorf("unseen %+v covers the text appearing at %.2f-%.2f s", u, r.From, r.To)
					}
				}
			}
		})
	}
}

func TestASingleSceneFilmSaysOneScene(t *testing.T) {
	e := testkit.New(t)
	p := prepare(t, e, testkit.FilmOverlay.Path(t))
	if want := "6.0 s, 16:9, 1 scene."; p.SummaryOpening != want {
		t.Errorf("summary opening %q, want %q", p.SummaryOpening, want)
	}
}

func TestAShortFilmThatKeepsMovingGetsTheLowerBound(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmWhip
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	// 0.9 a second of 6 s would be 5; the lower bound is 8.
	if len(p.Frames) != 8 {
		t.Errorf("%d frames %v, want the lower bound, 8", len(p.Frames), p.Frames)
	}
}

func TestALongFilmGetsAboutNineFramesInTenSeconds(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmLong
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	if len(p.Frames) != 18 {
		t.Errorf("%d frames for a %.0f s film, want 18", len(p.Frames), f.Duration)
	}
	if want := "20.0 s, 16:9, 4 scenes, a change every 5.0 s."; p.SummaryOpening != want {
		t.Errorf("summary opening %q, want %q", p.SummaryOpening, want)
	}
}

func TestAVeryLongFilmIsCappedAtTheUpperBound(t *testing.T) {
	if testing.Short() {
		t.Skip("long fixture")
	}
	e := testkit.New(t)
	f := testkit.FilmVeryLong
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	if len(p.Frames) != 120 {
		t.Errorf("%d frames for a %.0f s film, want the upper bound, 120", len(p.Frames), f.Duration)
	}
}

func TestBreakdownTakesOneFilm(t *testing.T) {
	e := testkit.New(t)
	if r := e.Run("breakdown"); r.Code != 1 {
		t.Errorf("exit %d, want 1", r.Code)
	}
}
