package e2e

import (
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type frameOut struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
}

type framesOut struct {
	Key struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"key"`
	Folder string     `json:"folder"`
	Scene  int        `json:"scene"`
	Start  float64    `json:"start"`
	End    float64    `json:"end"`
	Frames []frameOut `json:"frames"`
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

	check := func() {
		t.Helper()
		rec := readRequested(t, a.Folder)
		if len(rec.Frames) != len(want) {
			t.Fatalf("record holds %d frames, want %d: %+v", len(rec.Frames), len(want), rec.Frames)
		}
		for i, fr := range rec.Frames {
			if fr.Seconds != want[i].Seconds || filepath.Join(a.Folder, fr.Path) != want[i].Path {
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
			var folder string
			for i, r := range results {
				if r.Code != 0 {
					t.Fatalf("frames %s: exit %d\nstdout: %s\nstderr: %s", scenes[i], r.Code, r.Stdout, r.Stderr)
				}
				var out framesOut
				r.Decode(t, &out)
				folder = out.Folder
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
	lock := filepath.Join(first.Folder, "requested.json.lock")
	if err := os.WriteFile(lock, []byte("99999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(lock, old, old); err != nil {
		t.Fatal(err)
	}
	second := testkit.JSON[framesOut](e, "frames", path, "2")
	if rec := readRequested(t, first.Folder); len(rec.Frames) != len(first.Frames)+len(second.Frames) {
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
	// Another process holds the lock, and has for a minute: it is slow,
	// not dead, as long as it keeps the lock file open.
	lock := filepath.Join(first.Folder, "requested.json.lock")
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
	if rec := readRequested(t, first.Folder); len(rec.Frames) != len(first.Frames)+len(second.Frames) {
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
		if w := img.Bounds().Dx(); w != 960 || fr.Width != 960 || fr.Height != img.Bounds().Dy() {
			t.Errorf("frame %d is %dx%d (says %dx%d), want 960 wide", i, w, img.Bounds().Dy(), fr.Width, fr.Height)
		}
		if !blueish(img) {
			t.Errorf("frame %d at %.3f does not show scene 2's blue", i, fr.Seconds)
		}
	}
}
