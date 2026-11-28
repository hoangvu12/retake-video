package e2e

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type frameOut struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

// framesOut is all `frames` prints: the scene, its range and the stills.
type framesOut struct {
	Scene  int        `json:"scene"`
	Start  float64    `json:"start"`
	End    float64    `json:"end"`
	Frames []frameOut `json:"stills"`
}

// filmFolder is the film's folder, as `scenes` names it.
func filmFolder(t *testing.T, e *testkit.Env, film string) string {
	t.Helper()
	return testkit.JSON[struct {
		Folder string `json:"folder"`
	}](e, "scenes", film).Folder
}

// decodeJPEG opens a still and returns it.
func decodeJPEG(t *testing.T, path string) image.Image {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	img, _, err := image.Decode(fh)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return img
}

// blueish reports whether the centre of img is the cut fixture's solid
// blue (0x2050c0), give or take compression.
func blueish(img image.Image) bool {
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Min.X+b.Dx()/2, b.Min.Y+b.Dy()/2).RGBA()
	r, g, bl = r>>8, g>>8, bl>>8
	return near(float64(r), 0x20, 24) && near(float64(g), 0x50, 24) && near(float64(bl), 0xc0, 24)
}

func TestAnOutOfRangeSceneNamesTheValidRange(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmCuts.Path(t) // 3 scenes
	for _, cmd := range []string{"frames", "clip"} {
		for _, n := range []string{"0", "4"} {
			r := e.Run(cmd, path, n)
			var out struct{ Error string }
			r.Decode(t, &out)
			if r.Code != 1 || !strings.Contains(out.Error, "1 to 3") {
				t.Errorf("%s scene %s: exit %d, error %q; want exit 1 naming 1 to 3", cmd, n, r.Code, out.Error)
			}
		}
	}
}

type requestedOut struct {
	Source string `json:"source"`
	Frames []struct {
		Seconds float64 `json:"seconds"`
		Path    string  `json:"path"`
	} `json:"frames"`
}

func readRequested(t *testing.T, folder string) requestedOut {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(folder, "requested.json"))
	if err != nil {
		t.Fatalf("no seen-frames record: %v", err)
	}
	var r requestedOut
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRequestedFramesAreRecordedOnceAsSeen(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmCuts.Path(t)
	a := testkit.JSON[framesOut](e, "frames", path, "1")
	b := testkit.JSON[framesOut](e, "frames", path, "3")
	want := append(append([]frameOut(nil), a.Frames...), b.Frames...)
	folder := filmFolder(t, e, path)

	check := func() {
		t.Helper()
		rec := readRequested(t, folder)
		if len(rec.Frames) != len(want) {
			t.Fatalf("record holds %d frames, want %d: %+v", len(rec.Frames), len(want), rec.Frames)
		}
		for i, fr := range rec.Frames {
			if fr.Seconds != want[i].Seconds || filepath.Join(folder, fr.Path) != want[i].Path {
				t.Errorf("record entry %d %+v, want %.3f at %s", i, fr, want[i].Seconds, want[i].Path)
			}
		}
	}
	check()

	// A rerun reuses the stills and adds nothing.
	st, _ := os.Stat(a.Frames[0].Path)
	r := e.MustRun("frames", path, "1")
	var again framesOut
	r.Decode(t, &again)
	if len(again.Frames) != len(a.Frames) {
		t.Fatalf("rerun gave %d frames, first run %d", len(again.Frames), len(a.Frames))
	}
	if st2, _ := os.Stat(a.Frames[0].Path); !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("rerun rewrote %s", a.Frames[0].Path)
	}
	check()
}

func TestParallelFramesRunsKeepEveryStill(t *testing.T) {
	f := testkit.FilmLong // 4 scenes
	path := f.Path(t)
	// Several agents asking at once, two per scene: on a film not measured
	// yet (they all measure it too), and on one already measured (they all
	// add to the record at about the same moment).
	for _, measured := range []bool{false, true} {
		t.Run(fmt.Sprintf("measured=%v", measured), func(t *testing.T) {
			e := testkit.New(t)
			if measured {
				e.MustRun("scenes", path)
			}
			scenes := []string{"1", "2", "3", "4", "1", "2", "3", "4"}
			results := make([]testkit.Result, len(scenes))
			var wg sync.WaitGroup
			for i, n := range scenes {
				wg.Add(1)
				go func() {
					defer wg.Done()
					results[i] = e.Run("frames", path, n)
				}()
			}
			wg.Wait()
			want := map[float64]string{}
			folder := filmFolder(t, e, path)
			for i, r := range results {
				if r.Code != 0 {
					t.Fatalf("frames %s: exit %d\nstdout: %s\nstderr: %s", scenes[i], r.Code, r.Stdout, r.Stderr)
				}
				var out framesOut
				r.Decode(t, &out)
				for _, fr := range out.Frames {
					want[fr.Seconds] = fr.Path
				}
			}
			rec := readRequested(t, folder)
			got := map[float64]string{}
			for _, fr := range rec.Frames {
				got[fr.Seconds] = filepath.Join(folder, fr.Path)
			}
			if len(got) != len(want) || len(rec.Frames) != len(want) {
				t.Fatalf("record holds %d frames (%d times), want %d", len(rec.Frames), len(got), len(want))
			}
			for s, p := range want {
				if got[s] != p {
					t.Errorf("still at %.3f is %q in the record, want %q", s, got[s], p)
				}
			}
			left, _ := filepath.Glob(filepath.Join(folder, "*.tmp*"))
			more, _ := filepath.Glob(filepath.Join(folder, "frames", "*", "*.tmp*"))
			locks, _ := filepath.Glob(filepath.Join(folder, "*.lock"))
			if left = append(append(left, more...), locks...); len(left) > 0 {
				t.Errorf("temporary or lock files left behind: %v", left)
			}
		})
	}
}

func TestALockLeftByADeadFramesRunIsTakenOver(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmCuts.Path(t)
	first := testkit.JSON[framesOut](e, "frames", path, "1")
	folder := filmFolder(t, e, path)
	lock := filepath.Join(folder, "requested.json.lock")
	if err := os.WriteFile(lock, []byte("99999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	second := testkit.JSON[framesOut](e, "frames", path, "2")
	if rec := readRequested(t, folder); len(rec.Frames) != len(first.Frames)+len(second.Frames) {
		t.Errorf("record holds %d frames, want %d", len(rec.Frames), len(first.Frames)+len(second.Frames))
	}
	if _, err := os.Stat(lock); err == nil {
		t.Errorf("the stale lock is still there")
	}
}

func TestASlowLiveHolderKeepsItsLockHoweverOld(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmCuts.Path(t)
	first := testkit.JSON[framesOut](e, "frames", path, "1")
	folder := filmFolder(t, e, path)
	// Another process holds the lock, and has for a minute: it is slow,
	// not dead, as long as it keeps the lock file open.
	lock := filepath.Join(folder, "requested.json.lock")
	held, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	done := make(chan testkit.Result, 1)
	go func() { done <- e.Run("frames", path, "2") }()
	select {
	case r := <-done:
		t.Fatalf("frames finished while another process held the lock: exit %d\nstderr: %s", r.Code, r.Stderr)
	case <-time.After(2 * time.Second):
	}
	held.Close()
	r := <-done
	if r.Code != 0 {
		t.Fatalf("frames after the lock was let go: exit %d\nstdout: %s\nstderr: %s", r.Code, r.Stdout, r.Stderr)
	}
	var second framesOut
	r.Decode(t, &second)
	if rec := readRequested(t, folder); len(rec.Frames) != len(first.Frames)+len(second.Frames) {
		t.Errorf("record holds %d frames, want %d", len(rec.Frames), len(first.Frames)+len(second.Frames))
	}
}

func TestFramesAreQuarterSecondStillsAcrossTheScene(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts // scene 2 is solid blue from 2 s to 4 s
	out := testkit.JSON[framesOut](e, "frames", f.Path(t), "2")
	if out.Scene != 2 || !near(out.Start, 2, f.Frame()) || !near(out.End, 4, f.Frame()) {
		t.Fatalf("scene %d %.3f-%.3f, want scene 2 from 2 to 4", out.Scene, out.Start, out.End)
	}
	want := []float64{2, 2.25, 2.5, 2.75, 3, 3.25, 3.5, 3.75}
	if len(out.Frames) != len(want) {
		t.Fatalf("got %d frames %+v, want %v", len(out.Frames), out.Frames, want)
	}
	for i, fr := range out.Frames {
		if !near(fr.Seconds, want[i], f.Frame()) {
			t.Errorf("frame %d at %.3f, want %.2f", i, fr.Seconds, want[i])
		}
		img := decodeJPEG(t, fr.Path)
		if w := img.Bounds().Dx(); w != 960 {
			t.Errorf("frame %d is %dx%d, want 960 wide", i, w, img.Bounds().Dy())
		}
		if !blueish(img) {
			t.Errorf("frame %d at %.3f does not show scene 2's blue", i, fr.Seconds)
		}
	}
}

// frameOf is the frame a still of FilmCounter shows, failing when it shows
// none.
func frameOf(t *testing.T, path string) int {
	t.Helper()
	n := testkit.CounterAt(decodeJPEG(t, path))
	if n < 0 {
		t.Fatalf("%s shows no frame number", path)
	}
	return n
}

// Every still is the frame its seconds name, even where a frame's time has
// no exact 3-decimal form (24 fps): the frame at 2.041667 s is labelled
// 2.042, and the still at 2.042 shows that frame, not the next one.
func TestEveryStillShowsTheExactFrameItsSecondsName(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCounter
	path := f.Path(t)
	p := prepare(t, e, path)
	for _, fr := range p.Frames {
		if n := frameOf(t, fr.Path); round3(float64(n)/f.FPS) != fr.Seconds {
			t.Errorf("sampled still %.3f shows frame %d (%.3f s)", fr.Seconds, n, float64(n)/f.FPS)
		}
	}
	out := testkit.JSON[framesOut](e, "frames", path, "2")
	if out.Start != 2.042 {
		t.Errorf("scene 2 starts at %.3f, want 2.042 (frame 49)", out.Start)
	}
	for _, fr := range out.Frames {
		if n := frameOf(t, fr.Path); round3(float64(n)/f.FPS) != fr.Seconds {
			t.Errorf("frames still %.3f shows frame %d (%.3f s)", fr.Seconds, n, float64(n)/f.FPS)
		}
	}
	// A time sampled already is that same still, not a second copy.
	for _, s := range p.Frames {
		for _, fr := range out.Frames {
			if fr.Seconds == s.Seconds && fr.Path != s.Path {
				t.Errorf("frames wrote %s for %.3f, which is sampled as %s", fr.Path, fr.Seconds, s.Path)
			}
		}
	}
	if !slices.ContainsFunc(out.Frames, func(fr frameOut) bool { return fr.Seconds == 2.042 }) {
		t.Errorf("frames %+v, want the scene's first frame, 2.042", out.Frames)
	}
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// --from and --to fetch stills only inside a stretch of the scene, its end
// included (a changing stretch ends on a sampled frame).
func TestFramesFromToFetchesOnlyThatStretch(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCounter
	path := f.Path(t)
	out := testkit.JSON[framesOut](e, "frames", path, "2", "--from", "2.5", "--to", "3.1")
	var got []int
	for _, fr := range out.Frames {
		n := frameOf(t, fr.Path)
		got = append(got, n)
		if round3(float64(n)/f.FPS) != fr.Seconds {
			t.Errorf("still %.3f shows frame %d", fr.Seconds, n)
		}
		if !filepath.IsAbs(fr.Path) {
			t.Errorf("path %s is not a full path", fr.Path)
		}
	}
	// 2.5, 2.75 and 3.0 s are frames 60, 66 and 72; 3.1 s is frame 74.
	if want := []int{60, 66, 72, 74}; !slices.Equal(got, want) {
		t.Errorf("frames %v, want %v", got, want)
	}
	// A stretch outside the scene is refused.
	if r := e.Run("frames", path, "2", "--from", "0.2", "--to", "1"); r.Code != 1 {
		t.Errorf("a stretch before scene 2: exit %d, want 1", r.Code)
	}
}

// frames <film> --index lists every citable still once, in time order: the
// sampled frames and every still fetched since, each with its scene and
// full path, so a run reads one list instead of every frames output.
func TestFramesIndexListsEveryCitableStill(t *testing.T) {
	e, film, p, _ := preparedCuts(t)
	got := fetched(t, e, film, 2, "--from", "2.000", "--to", "3.000")
	var idx struct {
		Stills []struct {
			Seconds float64 `json:"seconds"`
			Scene   int     `json:"scene"`
			Path    string  `json:"path"`
		} `json:"stills"`
	}
	e.MustRun("frames", film, "--index").Decode(t, &idx)
	want := map[string]bool{}
	for _, fr := range p.Frames {
		want[fmt.Sprintf("%.3f", fr.Seconds)] = true
	}
	for _, s := range got {
		want[fmt.Sprintf("%.3f", s)] = true
	}
	if len(idx.Stills) != len(want) {
		t.Fatalf("index holds %d stills, want %d (sampled and fetched, each once): %+v", len(idx.Stills), len(want), idx.Stills)
	}
	for i, s := range idx.Stills {
		if !want[fmt.Sprintf("%.3f", s.Seconds)] {
			t.Errorf("index lists %.3f, which is no citable still", s.Seconds)
		}
		if i > 0 && s.Seconds <= idx.Stills[i-1].Seconds {
			t.Errorf("index not in time order at %.3f", s.Seconds)
		}
		if _, err := os.Stat(s.Path); err != nil || !filepath.IsAbs(s.Path) {
			t.Errorf("still %.3f: path %q should be a full path on disk", s.Seconds, s.Path)
		}
		if want := 1 + int(s.Seconds/2); s.Scene != want {
			t.Errorf("still %.3f is in scene %d, want %d", s.Seconds, s.Scene, want)
		}
	}
}

// Every time the CLI prints for citing has 3 decimals, trailing zeros kept
// (2.240, never 2.24), the way still names, task.md and claims.md write it:
// frames, frames --index, look and scenes alike.
func TestEveryCitableTimeIsPrintedWithThreeDecimals(t *testing.T) {
	e, film, p, _ := preparedCuts(t) // 25 fps: stills at 2.240, 2.520, …
	fetched(t, e, film, 2)
	time := regexp.MustCompile(`"(seconds|start|end|time|from|to|still)": (-?\d+(?:\.\d+)?)`)
	for _, args := range [][]string{
		{"frames", film, "2", "--from", "2.000", "--to", "3.000"},
		{"frames", film, "--index"},
		{"look", film, "2.24"},
		{"scenes", film},
		{"breakdown", film},
	} {
		out := e.MustRun(args...).Stdout
		ms := time.FindAllStringSubmatch(out, -1)
		if len(ms) == 0 {
			t.Fatalf("%v prints no times:\n%s", args, out)
		}
		for _, m := range ms {
			if !regexp.MustCompile(`^-?\d+\.\d{3}$`).MatchString(m[2]) {
				t.Errorf("%v prints %s %s, want 3 decimals", args, m[1], m[2])
			}
		}
	}
	_ = p
}
