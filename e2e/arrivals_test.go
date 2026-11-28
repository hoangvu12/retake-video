package e2e

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// arrivalRow is one row of the task file's Arrivals table.
type arrivalRow struct {
	scene      int
	from, to   float64
	crop       [4]float64
	hasPlacing bool
}

var arrivalLine = regexp.MustCompile("(?m)^\\| (\\d+) \\| (\\d+\\.\\d{3}) \\| (\\d+\\.\\d{3}) \\| ([^|]*)\\|$")
var cropArg = regexp.MustCompile("--crop (\\d+),(\\d+),(\\d+),(\\d+)")

func arrivalRows(t *testing.T, task string) []arrivalRow {
	t.Helper()
	_, sec, ok := strings.Cut(task, "## Arrivals (measured)\n")
	if !ok {
		t.Fatal("the task file has no Arrivals section")
	}
	sec, _, _ = strings.Cut(sec, "\n## ")
	var out []arrivalRow
	for _, m := range arrivalLine.FindAllStringSubmatch(sec, -1) {
		r := arrivalRow{}
		r.scene, _ = strconv.Atoi(m[1])
		r.from, _ = strconv.ParseFloat(m[2], 64)
		r.to, _ = strconv.ParseFloat(m[3], 64)
		if c := cropArg.FindStringSubmatch(m[4]); c != nil {
			r.hasPlacing = true
			for k := range 4 {
				r.crop[k], _ = strconv.ParseFloat(c[k+1], 64)
			}
		}
		out = append(out, r)
	}
	return out
}

// The task file lists the measured arrivals per scene, with where in the
// frame each lands and a look crop around it.
func TestTheTaskFileListsArrivalsWithWhereTheyLand(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmBuild.Path(t) // six squares land 0.2 s apart, 2.0-3.0 s, x 60-272 y 84-96 of 320x180
	p := prepare(t, e, film)
	rows := arrivalRows(t, readTask(t, p))
	if len(rows) != 1 {
		t.Fatalf("arrivals %+v, want the six squares as one", rows)
	}
	r := rows[0]
	if r.scene != 1 || !near(r.from, 2.0, 0.1) || !near(r.to, 3.0, 0.1) {
		t.Errorf("arrival %+v, want scene 1, 2.0-3.0 s", r)
	}
	// The crop holds the squares (18.75-85 % across, 46.7-53.3 % down) with
	// little more.
	x0, y0, x1, y1 := r.crop[0], r.crop[1], r.crop[0]+r.crop[2], r.crop[1]+r.crop[3]
	if !r.hasPlacing || x0 > 18.75 || x1 < 85 || y0 > 46.7 || y1 < 53.3 || x0 < 10 || x1 > 92 || y0 < 38 || y1 > 62 {
		t.Errorf("crop %v, want one around 18.75-85 %% by 46.7-53.3 %%", r.crop)
	}

	// A film where nothing arrives says so.
	q := prepare(t, e, testkit.FilmCuts.Path(t))
	if task := readTask(t, q); !strings.Contains(task, "## Arrivals (measured)\n\nNone measured") {
		t.Errorf("FilmCuts' task file should say no arrivals were measured")
	}
}

// buildDraft is a valid draft of FilmBuild (one 6 s scene) split into beats
// at the given times, each citing the given stills.
func buildDraft(p prepareOut, edges []float64, at [][]any) map[string]any {
	var bs []any
	for i := range at {
		bs = append(bs, map[string]any{"startSeconds": edges[i], "endSeconds": edges[i+1], "purpose": "proof",
			"shot": "a dark card", "onScreenText": nil, "at": at[i]})
	}
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	return map[string]any{
		"breakdown": map[string]any{
			"summary":         p.SummaryOpening + " Squares land.",
			"structure":       map[string]any{"type": "feature-tour", "note": "a held card", "at": []any{first}},
			"hook":            map[string]any{"onScreen": "a dark card", "whyItHolds": "squares land", "at": []any{first}},
			"beats":           bs,
			"typeTreatment":   map[string]any{"description": "no type", "at": []any{first}},
			"colourAndGround": map[string]any{"description": "a dark ground", "at": []any{first}},
			"endCard":         noEndCard(p, "no end card", last),
			"borrow":          []any{map[string]any{"idea": "land squares 0.2 s apart", "at": []any{first}}},
			"uncertainty":     []any{},
		},
		"acts":  []any{map[string]any{"title": "Build", "startSeconds": 0.0, "endSeconds": p.Video.DurationSeconds}},
		"model": "claude-opus-5-5",
	}
}

// An arrival inside a beat with no still the beat cites from it to 0.5 s
// after it is a visible change the beat may skip: a warning naming it, where
// it lands and the frames run to fetch a still of it.
func TestValidateWarnsOnAnArrivalTheBeatCitesNoStillOf(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmBuild.Path(t)
	p := prepare(t, e, film)
	dur := p.Video.DurationSeconds
	var early float64 // a sampled frame before the squares
	for _, fr := range p.Frames {
		if fr.Seconds < 1.9 {
			early = fr.Seconds
		}
	}
	afters := fetched(t, e, film, 1, "--from", "3.700", "--to", "5.000")
	if len(afters) == 0 {
		t.Fatal("no still fetched at 3.7-5.0 s")
	}
	late := afters[0] // well after the squares
	stills := fetched(t, e, film, 1, "--from", "2.000", "--to", "3.400")
	var in float64
	for _, s := range stills {
		if s >= 2.9 && s <= 3.4 {
			in = s
		}
	}
	if in == 0 {
		t.Fatalf("no still at 2.9-3.4 s: %v", stills)
	}
	d := buildDraft(p, []float64{0, 2, dur}, [][]any{{early}, {late}})
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.beats[1].at"), "2.0", "3.0", "scene 1", "--crop", "frames", "--from 2.0")

	beatAt(d, 1)["at"] = []any{in, late}
	if ws := warningsAt(t, e, film, p, d, "breakdown.beats[1].at"); len(ws) != 0 {
		t.Errorf("a still of the arrival cited: warnings %+v, want none", ws)
	}
}

// A first beat over 3 s that something arrives in after its first 1.5 s
// lumps a later change into the hook: a warning to end the hook before it.
func TestValidateWarnsOnAHookThatLumpsInALaterArrival(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmBuild.Path(t) // squares land 2.0-3.0 s
	p := prepare(t, e, film)
	dur := p.Video.DurationSeconds
	var all []any
	for _, fr := range p.Frames {
		all = append(all, fr.Seconds)
	}
	d := buildDraft(p, []float64{0, dur}, [][]any{all})
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.beats[0]"), "hook", "3 s", "1.5 s", "2.0")

	var before, after []any
	for _, fr := range p.Frames {
		if fr.Seconds < 2 {
			before = append(before, fr.Seconds)
		} else {
			after = append(after, fr.Seconds)
		}
	}
	d = buildDraft(p, []float64{0, 2, dur}, [][]any{before, after})
	if ws := warningsAt(t, e, film, p, d, "breakdown.beats[0]"); len(ws) != 0 {
		t.Errorf("a 2 s hook ending before the squares: warnings %+v, want none", ws)
	}
}

// An arrival starts at the first frame showing its ink, not where it
// settles: a caption fading in over 1.5-1.9 s is readable from about 1.6 s.
// A moment where far more ink goes than comes (a headline going as a small
// mark lands) reads as leaving, and no arrival row of the caption does.
func TestAnArrivalStartsWhereItsInkShowsAndALeavingRowSaysSo(t *testing.T) {
	e := testkit.New(t)
	fade := prepare(t, e, testkit.FilmFadeCaption.Path(t))
	task := readTask(t, fade)
	rows := arrivalRows(t, task)
	if len(rows) != 1 || rows[0].from < 1.5 || rows[0].from > 1.57 {
		t.Errorf("arrivals %+v, want the caption from its first faint frame (1.52-1.56 s), not where it settles", rows)
	}
	if strings.Contains(task, "| leaving:") {
		t.Errorf("a caption fading in is no leaving row:\n%s", task)
	}
	off := prepare(t, e, testkit.FilmHeadlineOff.Path(t))
	task = readTask(t, off)
	rows = arrivalRows(t, task)
	// It starts where the headline starts going (1.7 s), not where the
	// mark lands.
	if len(rows) != 1 || rows[0].from < 1.7 || rows[0].from > 1.85 {
		t.Fatalf("arrivals %+v, want one row from where the headline starts going (1.7 s)", rows)
	}
	if !leavingRow(task, rows[0].from) {
		t.Errorf("the headline going should read as leaving:\n%s", task)
	}
}

// leavingRow says whether the task file's Arrivals table marks the row
// starting at from as leaving.
func leavingRow(task string, from float64) bool {
	return strings.Contains(task, fmt.Sprintf("| %.3f | ", from)) &&
		regexp.MustCompile(fmt.Sprintf(`(?m)^\| \d+ \| %s \| \d+\.\d{3} \| leaving: `, regexp.QuoteMeta(fmt.Sprintf("%.3f", from)))).MatchString(task)
}

// A large change inside a scene in one frame (a window landing, a panel
// going) is too big for a step of ink and too small for a cut: it still
// gets a row at that frame, a leaving one where the panel goes.
func TestAOneFrameChangeInsideASceneGetsARow(t *testing.T) {
	e := testkit.New(t)
	p := prepare(t, e, testkit.FilmPanelJump.Path(t)) // panel lands at 1.5 s, goes at 3.5 s
	if len(p.Scenes) != 1 {
		t.Fatalf("scenes %+v, want one: the panel is no cut", p.Scenes)
	}
	task := readTask(t, p)
	rows := arrivalRows(t, task)
	var in, out *arrivalRow
	for i, r := range rows {
		if near(r.from, 1.5, 0.05) {
			in = &rows[i]
		}
		if near(r.from, 3.5, 0.05) {
			out = &rows[i]
		}
	}
	if in == nil || out == nil || len(rows) != 2 {
		t.Fatalf("arrivals %+v, want rows at 1.5 s and 3.5 s", rows)
	}
	if leavingRow(task, in.from) {
		t.Errorf("the panel landing reads as leaving:\n%s", task)
	}
	if !leavingRow(task, out.from) {
		t.Errorf("the panel going should read as leaving:\n%s", task)
	}
	if !in.hasPlacing || in.crop[0] < 40 || in.crop[0] > 52 {
		t.Errorf("the panel's crop %v, want one over the right half", in.crop)
	}
}

// A menu opening as the picture behind it dims arrives, though the dimming
// takes away more edges than the menu brings; the menu closing as the
// picture brightens back is the leaving.
func TestADimmingBehindAnArrivalIsNoLeaving(t *testing.T) {
	e := testkit.New(t)
	p := prepare(t, e, testkit.FilmMenuDim.Path(t)) // menu opens at 1.5 s, closes at 3.0 s
	task := readTask(t, p)
	rows := arrivalRows(t, task)
	var open, closed bool
	for _, r := range rows {
		switch {
		case near(r.from, 1.5, 0.05):
			open = true
			if leavingRow(task, r.from) {
				t.Errorf("the menu opening reads as leaving:\n%s", task)
			}
		case near(r.from, 3.0, 0.05):
			closed = true
			if !leavingRow(task, r.from) {
				t.Errorf("the menu closing should read as leaving:\n%s", task)
			}
		}
	}
	if !open || !closed || len(rows) != 2 {
		t.Errorf("arrivals %+v, want the menu opening at 1.5 s and closing at 3.0 s", rows)
	}
}

// A borrow idea that names a film time in seconds ties a reusable idea to
// this film's clock, and a loose one fails the onset rules: a warning to
// give what to copy and roughly how long it takes instead. Durations pass.
func TestValidateWarnsOnABorrowIdeaNamingAFilmTime(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmBuild.Path(t)
	p := prepare(t, e, film)
	dur := p.Video.DurationSeconds
	var all []any
	for _, fr := range p.Frames {
		all = append(all, fr.Seconds)
	}
	last := p.Frames[len(p.Frames)-1].Seconds
	d := buildDraft(p, []float64{0, 2, dur}, [][]any{all[:1], all[1:]})
	path := "breakdown.borrow[0].idea"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("a borrow idea giving durations: warnings %+v, want none", ws)
	}
	d["breakdown"].(map[string]any)["borrow"] = []any{map[string]any{
		"idea": fmt.Sprintf("land squares 0.2 s apart and hold the finished row until %.3f s", last), "at": []any{all[0], last}}}
	wantWarning(t, warningsAt(t, e, film, p, d, path), fmt.Sprintf("%.3f s", last), "film time", "how long", "beats")
}
