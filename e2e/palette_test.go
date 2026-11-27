package e2e

import (
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type colourOut struct {
	Hex   string  `json:"hex"`
	Share float64 `json:"share"`
}

type paletteOut struct {
	Colours []colourOut `json:"colours"`
	Scenes  []struct {
		Index   int         `json:"index"`
		Colours []colourOut `json:"colours"`
	} `json:"scenes"`
	Method string `json:"method"`
}

// rgbOf parses #rrggbb.
func rgbOf(t *testing.T, hex string) [3]float64 {
	t.Helper()
	if len(hex) != 7 || hex[0] != '#' {
		t.Fatalf("colour %q is not #rrggbb", hex)
	}
	var c [3]float64
	for i := range c {
		v, err := strconv.ParseUint(hex[1+2*i:3+2*i], 16, 8)
		if err != nil {
			t.Fatalf("colour %q: %v", hex, err)
		}
		c[i] = float64(v)
	}
	return c
}

// samePalette checks measured colours against the fixture's: every flat
// colour is there, give or take compression, with its share within 3 %, and
// nothing else covers more than 2 % of the picture.
func samePalette(t *testing.T, where string, got []colourOut, want []testkit.Colour) {
	t.Helper()
	used := make([]bool, len(got))
	for _, w := range want {
		wc := rgbOf(t, w.Hex)
		found := false
		for i, g := range got {
			gc := rgbOf(t, g.Hex)
			if used[i] || math.Abs(gc[0]-wc[0]) > 16 || math.Abs(gc[1]-wc[1]) > 16 || math.Abs(gc[2]-wc[2]) > 16 {
				continue
			}
			used[i], found = true, true
			if math.Abs(g.Share-w.Share) > 0.03 {
				t.Errorf("%s: %s covers %.3f, want %.3f", where, g.Hex, g.Share, w.Share)
			}
			break
		}
		if !found {
			t.Errorf("%s: no colour near %s in %+v", where, w.Hex, got)
		}
	}
	for i, g := range got {
		if !used[i] && g.Share > 0.02 {
			t.Errorf("%s: %s covers %.3f, but the film has no such colour", where, g.Hex, g.Share)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i].Share > got[i-1].Share {
			t.Errorf("%s: colours %+v are not largest share first", where, got)
		}
	}
}

func TestPreparingMeasuresTheFilmsPalette(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmColours
	var p struct {
		prepareOut
		Palette paletteOut `json:"palette"`
	}
	e.MustRun("breakdown", f.Path(t), "--full").Decode(t, &p)
	samePalette(t, "film", p.Palette.Colours, f.Colours)
	if len(p.Palette.Scenes) != len(f.SceneColours) {
		t.Fatalf("palette scenes %+v, want %d", p.Palette.Scenes, len(f.SceneColours))
	}
	for i, sc := range p.Palette.Scenes {
		if sc.Index != i+1 {
			t.Errorf("palette scene %d has index %d", i+1, sc.Index)
		}
		samePalette(t, "scene "+strconv.Itoa(sc.Index), sc.Colours, f.SceneColours[i])
	}
	if p.Palette.Method == "" {
		t.Errorf("the palette should say how it was measured")
	}
	task := readTask(t, p.prepareOut)
	for _, c := range p.Palette.Colours {
		if !strings.Contains(task, c.Hex) {
			t.Errorf("the task file lacks the measured colour %s", c.Hex)
		}
	}
	if !strings.Contains(task, "colourAndGround") {
		t.Errorf("the task file should tie the palette to colourAndGround")
	}
}

func TestTheCheckedBreakdownCarriesThePaletteAndTheDraftMayNot(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmColours.Path(t)
	var p struct {
		prepareOut
		Palette paletteOut `json:"palette"`
	}
	e.MustRun("breakdown", film, "--full").Decode(t, &p)

	d := oneBeatDraft(p.prepareOut)
	d["palette"] = map[string]any{"colours": []any{map[string]any{"hex": "#00ff00", "share": 1}}}
	writeDraft(t, p.prepareOut, d)
	wantProblem(t, invalid(t, e, film), "palette", "filled in by the CLI")

	writeDraft(t, p.prepareOut, oneBeatDraft(p.prepareOut))
	testkit.JSON[validateOut](e, "validate", film)
	var c struct {
		State   string     `json:"state"`
		Palette paletteOut `json:"palette"`
	}
	e.MustRun("breakdown", film).Decode(t, &c)
	if c.State != "ready" || !reflect.DeepEqual(c.Palette, p.Palette) {
		t.Errorf("checked breakdown (%s) palette %+v, want the measured %+v", c.State, c.Palette, p.Palette)
	}
}
