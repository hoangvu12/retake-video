package e2e

import (
	"encoding/json"
	"image"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
