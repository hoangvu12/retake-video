package e2e

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
	Seconds  float64     `json:"seconds"`
	Path     string      `json:"path"`
	Width    int         `json:"width"`
	Height   int         `json:"height"`
	Crop     *boxOut     `json:"crop"`
	Content  *contentOut `json:"content"`
	Mean     string      `json:"mean"`
	Dominant string      `json:"dominant"`
	Ground   string      `json:"ground"`
}

// contentOut is look's content box; w is null when it is clipped at the
// left or right, h when at the top or bottom.
type contentOut struct {
	X       float64   `json:"x"`
	Y       float64   `json:"y"`
	W       *float64  `json:"w"`
	H       *float64  `json:"h"`
	Clipped []string  `json:"clipped"`
	Note    string    `json:"note"`
	Ink     string    `json:"ink"`
	Lines   []lineOut `json:"lines"`
}

// lineOut is one line of text in a look box: its top and height to the
// baseline, and the depth of its descenders below, in % of the frame.
type lineOut struct {
	Y         float64 `json:"y"`
	H         float64 `json:"h"`
	Descender float64 `json:"descender"`
}

// box is the content box when it is whole (not clipped, with its size).
func (c *contentOut) box() *boxOut {
	if c == nil || len(c.Clipped) > 0 || c.W == nil || c.H == nil {
		return nil
	}
	return &boxOut{c.X, c.Y, *c.W, *c.H}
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
	if !boxNear(whole.Content.box(), boxOut{0, 0, 50, 50}, 1.5) {
		t.Errorf("content %+v, want the white box at 0,0 50x50 %%", whole.Content)
	}
	if !hexNear(t, whole.Dominant, blue, 8) || !hexNear(t, whole.Mean, mix, 8) {
		t.Errorf("dominant %s, mean %s; want about #2050c0 and the 3:1 mix of blue and white", whole.Dominant, whole.Mean)
	}

	crop := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "0,0,75,75")
	if !boxNear(crop.Crop, boxOut{0, 0, 75, 75}, 0.01) {
		t.Errorf("crop %+v, want 0,0 75x75", crop.Crop)
	}
	if b := decodeJPEG(t, crop.Path).Bounds(); b.Dx() != 240 || b.Dy() != 135 || crop.Width != 240 || crop.Height != 135 {
		t.Errorf("crop still %dx%d (says %dx%d), want 240x135", b.Dx(), b.Dy(), crop.Width, crop.Height)
	}
	// The box meets the crop only at the frame's own edges: it is whole.
	if !boxNear(crop.Content.box(), boxOut{0, 0, 50, 50}, 1.5) {
		t.Errorf("content %+v, want the whole white box at 0,0 50x50 %% of the frame", crop.Content)
	}
	if crop.Path == whole.Path {
		t.Errorf("a crop overwrote the whole frame's still %s", whole.Path)
	}

	// A crop cutting through the box: the content runs into the crop's top
	// and left edges, so its size is unknown and the crop should be wider.
	cut := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "25,25,50,50")
	if c := cut.Content; c == nil || !slices.Equal(c.Clipped, []string{"left", "top"}) || c.W != nil || c.H != nil || !strings.Contains(c.Note, "widen") ||
		!strings.Contains(c.Note, "left") || !strings.Contains(c.Note, "top") || strings.Contains(c.Note, "right") {
		t.Errorf("content %+v, want clipped [left top] with null w and h and a note to widen the crop at its left and top", c)
	}
	if c := cut.Content; c != nil && (!near(c.X, 25, 1.5) || !near(c.Y, 25, 1.5)) {
		t.Errorf("clipped content at %.2f,%.2f, want the crop's corner 25,25", c.X, c.Y)
	}

	plain := testkit.JSON[lookOut](e, "look", path, "3.5", "--crop", "60,60,20,20")
	if plain.Content != nil || !hexNear(t, plain.Dominant, blue, 8) {
		t.Errorf("a plain blue crop: content %+v, dominant %s; want none and blue", plain.Content, plain.Dominant)
	}
	if whole.Content == nil || len(whole.Content.Clipped) != 0 || whole.Content.Clipped == nil {
		t.Errorf("a whole box: content %+v, want clipped an empty list", whole.Content)
	}
}

// A crop through one capital of touching or glowing letters runs into its
// left and right edges, but not its top or bottom: the height (the cap
// height) still stands, only the width is unknown. Likewise a crop clipped
// only at the top or bottom keeps its width.
func TestLookKeepsTheHeightOfABoxClippedOnlyAtTheSides(t *testing.T) {
	e := testkit.New(t)
	// Glowing type 40 px of 180 tall (22.22 %) from y 70 px (38.89 %),
	// 12.5-87.5 % of the width.
	path := testkit.FilmGlowType.Path(t)
	whole := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "5,20,90,60")
	if !boxNear(whole.Content.box(), boxOut{12.5, 38.89, 75, 22.22}, 1.5) {
		t.Fatalf("whole word: content %+v, want 12.5,38.89 75x22.22 %%", whole.Content)
	}
	sides := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "30,20,20,60")
	c := sides.Content
	if c == nil || !slices.Equal(c.Clipped, []string{"left", "right"}) || c.W != nil || c.H == nil ||
		!near(*c.H, *whole.Content.H, 0.6) || !near(c.Y, whole.Content.Y, 0.6) {
		t.Fatalf("content %+v, want clipped [left right] with w null and the whole word's h %.2f %%", c, *whole.Content.H)
	}
	if !strings.Contains(c.Note, "width is unknown") || strings.Contains(c.Note, "height is unknown") {
		t.Errorf("note %q should say only the width is unknown", c.Note)
	}
	// Clipped at the top and bottom only: the width stands. (The type fills
	// most of this crop, so the card is named as the ground.)
	ends := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "5,45,90,5", "--ground", "#101418")
	c = ends.Content
	if c == nil || !slices.Equal(c.Clipped, []string{"top", "bottom"}) || c.H != nil || c.W == nil || !near(*c.W, *whole.Content.W, 0.6) {
		t.Fatalf("content %+v, want clipped [top bottom] with h null and the whole word's w %.2f %%", c, *whole.Content.W)
	}
}

// A crop holding several lines of text (rows of ink with gaps between)
// gives each line's own height in content.lines, and its note says the box
// spans them. A line's height runs from its top to its baseline: the
// descenders below (g, p, y) are left out and given apart.
func TestLookSplitsACropIntoLinesAndLeavesOutDescenders(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmTypeLines.Path(t) // "TYPE" over "Typography", 48 px Arial on 360 px
	both := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "2,5,90,80")
	c := both.Content
	if c == nil || c.H == nil || len(c.Lines) != 2 {
		t.Fatalf("content %+v, want a whole box with two lines", c)
	}
	caps, mixed := c.Lines[0], c.Lines[1]
	// Arial's cap height is 0.716 em: 34 px of 360, 9.5 %.
	if !near(caps.H, 9.5, 0.8) || caps.Descender != 0 {
		t.Errorf("TYPE: line %+v, want a cap height about 9.5 %% and no descender", caps)
	}
	if !near(mixed.H, caps.H, 0.6) || mixed.Descender < 2 {
		t.Errorf("Typography: line %+v, want the height of TYPE (%.2f %%) to the baseline and descenders of 2 %% or more below", mixed, caps.H)
	}
	if mixed.Y < caps.Y+caps.H || !near(*c.H, mixed.Y+mixed.H+mixed.Descender-caps.Y, 0.6) {
		t.Errorf("lines %+v in a box from %.2f %% %.2f %% tall: want the second below the first, the box around both", c.Lines, c.Y, *c.H)
	}
	if !strings.Contains(c.Note, "2 lines") || !strings.Contains(c.Note, "lines") {
		t.Errorf("note %q should say the box spans 2 lines", c.Note)
	}

	// One line with descenders: its h is the box's, its line's height
	// leaves the descenders out.
	one := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "2,38,90,30").Content
	if one == nil || one.H == nil || len(one.Lines) != 1 || !near(one.Lines[0].H, caps.H, 0.6) || !near(*one.H, one.Lines[0].H+one.Lines[0].Descender, 0.6) {
		t.Errorf("Typography alone: content %+v, want one line of TYPE's height (%.2f %%) plus its descenders", one, caps.H)
	} else if !strings.Contains(one.Note, "descender") {
		t.Errorf("note %q should say the descenders are left out", one.Note)
	}
	// Capitals alone: one line, no note.
	cap1 := testkit.JSON[lookOut](e, "look", path, "2", "--crop", "2,5,90,30").Content
	if cap1 == nil || len(cap1.Lines) != 1 || !near(cap1.Lines[0].H, *cap1.H, 0.01) || cap1.Note != "" {
		t.Errorf("TYPE alone: content %+v, want one line as tall as the box and no note", cap1)
	}
}

// Lines set close are still lines: a small line a short gap over a big one
// is not a dot or an accent of it, and lines of capitals a few px apart,
// joined by faint ink, split where the ink clearly dips. Each line gives
// its own cap height, and the note says the box spans them.
func TestLookSplitsLinesSetClose(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmCloseLines.Path(t)
	for _, tc := range []struct {
		name, crop string
		want       []float64 // each line's cap height, % of the frame's height
	}{
		{"CHAPTER 1 over STAMPEDE", "2,10,96,35", []float64{3.2, 12.7}},
		{"TO 20 / NUCLEAR / PLANTS", "2,58,96,40", []float64{5.6, 5.6, 5.6}},
	} {
		c := testkit.JSON[lookOut](e, "look", path, "2", "--crop", tc.crop).Content
		if c == nil || c.H == nil || len(c.Lines) != len(tc.want) {
			t.Errorf("%s: content %+v, want a whole box with %d lines", tc.name, c, len(tc.want))
			continue
		}
		for i, l := range c.Lines {
			if !near(l.H, tc.want[i], 0.6) {
				t.Errorf("%s: line %d %+v, want a cap height about %.1f %%", tc.name, i+1, l, tc.want[i])
			}
		}
		if !strings.Contains(c.Note, fmt.Sprintf("%d lines", len(tc.want))) {
			t.Errorf("%s: note %q should say the box spans %d lines", tc.name, c.Note, len(tc.want))
		}
	}
}

// Content clipped on a ground that isn't flat (a gradient, or a dominant
// colour that is not the corners') gets a hint to name the ground with
// --ground, with a colour sampled from the crop's corners; on a flat
// ground, or with --ground given, there is no hint.
func TestLookHintsAtTheGroundWhenClippedOnAGroundThatIsNotFlat(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmGradientCard.Path(t) // grey 48 to 176 left to right, a white bar at 60-260 px
	c := testkit.JSON[lookOut](e, "look", path, "1", "--crop", "30,35,40,30").Content
	if c == nil || len(c.Clipped) == 0 || !strings.Contains(c.Note, "--ground '#") {
		t.Fatalf("content %+v, want it clipped with a hint to pass --ground", c)
	}
	i := strings.Index(c.Note, "--ground '#")
	hex := c.Note[i+len("--ground '") : i+len("--ground '")+7]
	// The crop spans x 96-224 px: the corners' grey is about 48+128*0.5.
	if !hexNear(t, hex, [3]float64{112, 112, 112}, 24) {
		t.Errorf("suggested ground %s, want a grey near the crop's middle, about #707070", hex)
	}
	named := testkit.JSON[lookOut](e, "look", path, "1", "--crop", "30,35,40,30", "--ground", hex).Content
	if named == nil || strings.Contains(named.Note, "--ground") {
		t.Errorf("with --ground given: content %+v, want no hint", named)
	}
	// A flat blue ground, the white box in one corner of the crop: no hint.
	flat := testkit.JSON[lookOut](e, "look", testkit.FilmColours.Path(t), "4", "--crop", "25,25,50,50").Content
	if flat == nil || len(flat.Clipped) == 0 || strings.Contains(flat.Note, "--ground") {
		t.Errorf("flat ground: content %+v, want it clipped with no hint", flat)
	}
}

// Text inside a filled shape (a pill, card or button) of one flat colour is
// measured against the shape as its ground: the box and its line are the
// text's, not the pill's, and the note says so. A filled shape with nothing
// inside stays the box.
func TestLookMeasuresTheTextInsideAFilledShape(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmPillText.Path(t) // a white pill 150-200 px down (13.9 %), dark 20 px type inside
	out := testkit.JSON[lookOut](e, "look", path, "1", "--crop", "10,35,80,30")
	c := out.Content
	if c == nil || c.H == nil || c.W == nil || len(c.Lines) != 1 {
		t.Fatalf("content %+v, want a whole box of one line", c)
	}
	// The box holds the descenders (of y); the line is the cap height.
	if *c.H > 6.5 || !near(c.Lines[0].H, 4.0, 0.6) {
		t.Errorf("box h %.2f, line %+v: want the text's (cap height about 4.0 %%), not the pill's 13.9 %%", *c.H, c.Lines[0])
	}
	if c.Y < 150.0/360*100 || c.Y+*c.H > 200.0/360*100 || c.X < 100.0/640*100 || *c.W > 400.0/640*100 {
		t.Errorf("box %+v, want it inside the pill (x 15.6-84.4 %%, y 41.7-55.6 %%)", c)
	}
	if !hexNear(t, c.Ink, [3]float64{0x20, 0x20, 0x20}, 24) {
		t.Errorf("ink %s, want the text's dark grey", c.Ink)
	}
	if !strings.Contains(c.Note, "filled shape") || !strings.Contains(c.Note, "ground") {
		t.Errorf("note %q, want it to say the text was measured inside a filled shape, as its ground", c.Note)
	}
	// Inside the pill, on its white: the type and the send button side by
	// side. The box is the type's, the button left out, and the note says so.
	in := testkit.JSON[lookOut](e, "look", path, "1", "--crop", "18,42.5,65.5,12").Content
	if in == nil || in.H == nil || len(in.Lines) != 1 || *in.H > 6.5 || !near(in.Lines[0].H, 4.0, 0.6) || in.X+*in.W > 494.0/640*100 {
		t.Errorf("inside the pill: content %+v, want the type's box (cap height about 4.0 %%), not the 9.4 %% button", in)
	} else if !strings.Contains(in.Note, "button") {
		t.Errorf("inside the pill: note %q, want it to say the button beside the text was left out", in.Note)
	}
	// A white box with nothing inside it: the box itself.
	empty := testkit.JSON[lookOut](e, "look", testkit.FilmGlowType.Path(t), "1", "--crop", "5,20,90,60").Content
	if empty == nil || empty.H == nil || !near(*empty.H, 22.22, 1.5) || strings.Contains(empty.Note, "filled shape") {
		t.Errorf("a filled bar with nothing inside: content %+v, want the bar (h about 22.2 %%)", empty)
	}
}

// The content's ink is its main colour that differs from the ground: white
// type on blue is white, whatever the crop's mean.
func TestLookReportsTheInkOfTheContent(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmColours.Path(t)
	out := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "25,25,50,50")
	if out.Content == nil || !hexNear(t, out.Content.Ink, [3]float64{255, 255, 255}, 8) || !hexNear(t, out.Dominant, [3]float64{0x20, 0x50, 0xc0}, 8) {
		t.Errorf("content %+v, dominant %s: want white ink on the blue ground", out.Content, out.Dominant)
	}
	if out.Ground != out.Dominant {
		t.Errorf("ground %s, want the dominant colour %s when none is named", out.Ground, out.Dominant)
	}
}

// When the content covers most of the crop (a white window on a near-white
// ground, a white phone on violet), the dominant colour is the content's,
// not the ground's. --ground names the ground, and the box is measured
// against it.
func TestLookMeasuresAgainstANamedGround(t *testing.T) {
	e := testkit.New(t)
	path := testkit.FilmColours.Path(t)
	// The white box fills 25 of the crop's 36 parts: white dominates.
	wrong := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "0,0,60,60")
	if !hexNear(t, wrong.Dominant, [3]float64{255, 255, 255}, 8) {
		t.Fatalf("dominant %s, want the box's white (the test needs the wrong side to win)", wrong.Dominant)
	}
	if wrong.Content.box() != nil && boxNear(wrong.Content.box(), boxOut{0, 0, 50, 50}, 1.5) {
		t.Fatalf("without --ground the box was found anyway: %+v", wrong.Content)
	}
	right := testkit.JSON[lookOut](e, "look", path, "4", "--crop", "0,0,60,60", "--ground", "#2050c0")
	if !boxNear(right.Content.box(), boxOut{0, 0, 50, 50}, 1.5) || !hexNear(t, right.Content.Ink, [3]float64{255, 255, 255}, 8) {
		t.Errorf("content %+v, want the white box at 0,0 50x50 %% in white ink", right.Content)
	}
	if right.Ground != "#2050c0" || !hexNear(t, right.Dominant, [3]float64{255, 255, 255}, 8) {
		t.Errorf("ground %s, dominant %s: want the named ground and the measured dominant", right.Ground, right.Dominant)
	}
	if r := e.Run("look", path, "4", "--ground", "blue"); r.Code != 1 {
		t.Errorf("--ground blue: exit %d, want 1 (a hex colour)", r.Code)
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
