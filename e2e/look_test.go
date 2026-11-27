package e2e

import (
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type boxOut struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

type lookOut struct {
	Seconds  float64 `json:"seconds"`
	Path     string  `json:"path"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Crop     *boxOut `json:"crop"`
	Content  *boxOut `json:"content"`
	Mean     string  `json:"mean"`
	Dominant string  `json:"dominant"`
}

// hexNear says whether #rrggbb is within tol of want in every channel.
func hexNear(t *testing.T, got string, want [3]float64, tol float64) bool {
	t.Helper()
	if len(got) != 7 || got[0] != '#' {
		t.Fatalf("colour %q is not #rrggbb", got)
	}
	for c := range 3 {
		v, err := strconv.ParseUint(got[1+2*c:3+2*c], 16, 8)
		if err != nil {
			t.Fatalf("colour %q: %v", got, err)
		}
		if !near(float64(v), want[c], tol) {
			return false
		}
	}
	return true
}

func boxNear(b *boxOut, want boxOut, tol float64) bool {
	return b != nil && near(b.X, want.X, tol) && near(b.Y, want.Y, tol) && near(b.W, want.W, tol) && near(b.H, want.H, tol)
}

// `look` writes the exact frame at full size, and counts it as seen at its
// time.
func TestLookWritesTheExactFrameAtFullSizeAndCountsItAsSeen(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCounter
	path := f.Path(t)
	out := testkit.JSON[lookOut](e, "look", path, "2.042")
	if out.Seconds != 2.042 {
		t.Errorf("seconds %.3f, want 2.042", out.Seconds)
	}
	img := decodeJPEG(t, out.Path)
	if b := img.Bounds(); b.Dx() != 320 || b.Dy() != 180 || out.Width != 320 || out.Height != 180 {
		t.Errorf("still %dx%d (says %dx%d), want the film's 320x180", b.Dx(), b.Dy(), out.Width, out.Height)
	}
	if n := testkit.CounterAt(img); n != 49 {
		t.Errorf("look at 2.042 shows frame %d, want 49", n)
	}
	if !filepath.IsAbs(out.Path) || filepath.Base(filepath.Dir(out.Path)) != "look" {
		t.Errorf("path %s should be a full path in the film's look folder", out.Path)
	}
	// A time between frames is the nearest frame.
	if mid := testkit.JSON[lookOut](e, "look", path, "2.05"); mid.Seconds != 2.042 {
		t.Errorf("look at 2.05 s gives %.3f, want 2.042", mid.Seconds)
	}
	rec := readRequested(t, filmFolder(t, e, path))
	if !slices.ContainsFunc(rec.Frames, func(fr struct {
		Seconds float64 `json:"seconds"`
		Path    string  `json:"path"`
	}) bool {
		return fr.Seconds == 2.042
	}) {
		t.Errorf("requested.json %+v should hold the look still at 2.042", rec.Frames)
	}
}

// FilmColours from 3 s: solid blue (#2050c0) with a white box over its
// top-left quarter.
func TestLookMeasuresTheContentBoxAndTheColours(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmColours.Path(t)
	blue, white := [3]float64{0x20, 0x50, 0xc0}, [3]float64{255, 255, 255}
	mix := [3]float64{}
	for c := range 3 {
		mix[c] = 0.75*blue[c] + 0.25*white[c]
	}

	whole := testkit.JSON[lookOut](e, "look", path, "4")
	if whole.Crop != nil {
		t.Errorf("crop %+v, want none", whole.Crop)
	}
	if !boxNear(whole.Content, boxOut{0, 0, 50, 50}, 1.5) {
		t.Errorf("content %+v, want the white box at 0,0 50x50 %%", whole.Content)
	}
	if !hexNear(t, whole.Dominant, blue, 8) || !hexNear(t, whole.Mean, mix, 8) {
		t.Errorf("dominant %s, mean %s; want about #2050c0 and the 3:1 mix of blue and white", whole.Dominant, whole.Mean)
	}

	crop := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "25,25,50,50")
	if !boxNear(crop.Crop, boxOut{25, 25, 50, 50}, 0.01) {
		t.Errorf("crop %+v, want 25,25 50x50", crop.Crop)
	}
	if b := decodeJPEG(t, crop.Path).Bounds(); b.Dx() != 160 || b.Dy() != 90 || crop.Width != 160 || crop.Height != 90 {
		t.Errorf("crop still %dx%d (says %dx%d), want 160x90", b.Dx(), b.Dy(), crop.Width, crop.Height)
	}
	// In % of the frame, not of the crop.
	if !boxNear(crop.Content, boxOut{25, 25, 25, 25}, 1.5) {
		t.Errorf("content %+v, want the box's corner at 25,25 25x25 %% of the frame", crop.Content)
	}
	if crop.Path == whole.Path {
		t.Errorf("a crop overwrote the whole frame's still %s", whole.Path)
	}

	plain := testkit.JSON[lookOut](e, "look", path, "3.5", "--crop", "60,60,20,20")
	if plain.Content != nil || !hexNear(t, plain.Dominant, blue, 8) {
		t.Errorf("a plain blue crop: content %+v, dominant %s; want none and blue", plain.Content, plain.Dominant)
	}
}

func TestLookGridDrawsLinesEveryTenPercent(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmColours.Path(t)
	plain := decodeJPEG(t, testkit.JSON[lookOut](e, "look", path, "4").Path)
	grid := testkit.JSON[lookOut](e, "look", path, "4", "--grid")
	img := decodeJPEG(t, grid.Path)
	// On the blue, x = 70 % (px 224) is a grid line; 75 % (px 240) is not.
	line, off := img.At(224, 140), img.At(240, 140)
	if same(line, plain.At(224, 140)) || !same(off, plain.At(240, 140)) {
		t.Errorf("grid at 70%% %v (plain %v), at 75%% %v (plain %v): want a line only at 70%%",
			line, plain.At(224, 140), off, plain.At(240, 140))
	}
	if !hexNear(t, grid.Dominant, [3]float64{0x20, 0x50, 0xc0}, 8) {
		t.Errorf("dominant %s: the grid must not change the measurement", grid.Dominant)
	}
}

func same(a, b interface{ RGBA() (r, g, b, a uint32) }) bool {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	d := func(x, y uint32) float64 { return float64(int(x>>8) - int(y>>8)) }
	return near(d(ar, br), 0, 24) && near(d(ag, bg), 0, 24) && near(d(ab, bb), 0, 24)
}

func TestLookRefusesBadArguments(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmColours.Path(t)
	for _, args := range [][]string{
		{path},
		{path, "abc"},
		{path, "99"},
		{path, "1", "--crop", "10,10,10"},
		{path, "1", "--crop", "95,10,10,10"},
		{path, "1", "--crop", "10,10,0,10"},
	} {
		if r := e.Run(append([]string{"look"}, args...)...); r.Code != 1 {
			t.Errorf("look %v: exit %d, want 1", args, r.Code)
		}
	}
}
