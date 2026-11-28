package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// frameCommands are the `frames` commands the next steps list, one per
// line, each as "- `retake-video frames …`".
func frameCommands(p prepareOut) []string {
	var out []string
	for _, m := range regexp.MustCompile("(?m)^\\s*- `(retake-video frames [^`]+)`").FindAllStringSubmatch(strings.Join(p.Next, "\n"), -1) {
		out = append(out, m[1])
	}
	return out
}

// frameRuns are the `frames` runs the next steps list for one scene: each
// run's --from and --to (0, 0 for the whole scene) and --step (0: none).
type frameRun struct{ from, to, step float64 }

func frameRuns(t *testing.T, p prepareOut, film string, scene int) []frameRun {
	t.Helper()
	re := regexp.MustCompile("^" + regexp.QuoteMeta(fmt.Sprintf("retake-video frames %s %d", filepath.ToSlash(film), scene)) +
		`(?: --from (\d+\.\d+) --to (\d+\.\d+))?(?: --step (\d+\.\d+))?(?: --sheet)?$`)
	var out []frameRun
	for _, cmd := range frameCommands(p) {
		m := re.FindStringSubmatch(cmd)
		if m == nil {
			continue
		}
		var r frameRun
		for i, v := range []*float64{&r.from, &r.to, &r.step} {
			if m[i+1] != "" {
				*v, _ = strconv.ParseFloat(m[i+1], 64)
			}
		}
		out = append(out, r)
	}
	return out
}

// Stretches of one scene that overlap or touch are fetched in one `frames`
// run, not again for each stretch.
func TestTheNextStepsFetchOverlappingStretchesOfASceneOnce(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmLongBuild.Path(t) // 64 s: scene 2 is 20-42 s, with arrivals every 4 s
	p := prepare(t, e, film)
	var stretches []unseenOut
	for _, u := range append(append([]unseenOut{}, p.Unseen...), p.Changing...) {
		for _, s := range u.Scenes {
			if s == 2 {
				stretches = append(stretches, u)
			}
		}
	}
	if len(stretches) < 3 {
		t.Fatalf("scene 2 has stretches %+v, want several that touch", stretches)
	}
	var plain []frameRun
	for _, r := range frameRuns(t, p, film, 2) {
		if r.step == 0 {
			plain = append(plain, r)
		}
	}
	if len(plain) != 1 {
		t.Fatalf("scene 2's frames runs %+v, want one for its touching stretches:\n%s", plain, strings.Join(p.Next, "\n"))
	}
	for _, s := range stretches {
		if s.From < plain[0].from-0.0005 || s.To > plain[0].to+0.0005 {
			t.Errorf("the run %.3f-%.3f leaves the stretch %+v out", plain[0].from, plain[0].to, s)
		}
	}
	if task := readTask(t, p); !strings.Contains(task, fmt.Sprintf("frames %s 2 --from %.3f --to %.3f --sheet`", filepath.ToSlash(film), plain[0].from, plain[0].to)) {
		t.Errorf("the task file should list the merged run")
	}
}

// A changing stretch that runs into a scene change (typing cut off by a
// dissolve) is fetched densely, a still every 2 or 3 frames, up to where the
// change begins, so its last legible state is seen.
func TestAChangingStretchRunningIntoASceneChangeIsFetchedDensely(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmTypingDissolve // typing until a cross-fade from 3.0 s
	film := f.Path(t)
	p := prepare(t, e, film)
	if len(p.Scenes) != 2 || p.Scenes[1].Transition == nil {
		t.Fatalf("scenes %+v, want two", p.Scenes)
	}
	change := p.Scenes[1].Transition.From
	var dense []frameRun
	for _, r := range frameRuns(t, p, film, 1) {
		if r.step > 1.5*f.Frame() { // not the every-frame run before each change
			dense = append(dense, r)
		}
	}
	if len(dense) != 1 || !near(dense[0].to, change, 0.0005) || dense[0].to-dense[0].from < 1 {
		t.Fatalf("scene 1's dense runs %+v, want one of a second or more up to the change at %.3f:\n%s", dense, change, strings.Join(p.Next, "\n"))
	}
	r := dense[0]
	out := testkit.JSON[framesOut](e, "frames", film, "1", "--from", fmt.Sprintf("%.3f", r.from), "--to", fmt.Sprintf("%.3f", r.to),
		"--step", strconv.FormatFloat(r.step, 'f', -1, 64))
	if len(out.Frames) == 0 || !near(out.Frames[len(out.Frames)-1].Seconds, change, f.Frame()) {
		t.Fatalf("dense stills %+v, want them up to %.3f", out.Frames, change)
	}
	// The last still is the change's own start, however close.
	for i := 1; i < len(out.Frames); i++ {
		least := 2 * f.Frame()
		if i == len(out.Frames)-1 {
			least = f.Frame()
		}
		if gap := out.Frames[i].Seconds - out.Frames[i-1].Seconds; gap < least-0.001 || gap > 3*f.Frame()+0.001 {
			t.Errorf("stills %.3f and %.3f are %.3f s apart, want 2 or 3 frames", out.Frames[i-1].Seconds, out.Frames[i].Seconds, gap)
		}
	}
	// A film with no changing text cut off gets no dense run.
	cuts := testkit.FilmCuts.Path(t)
	pc := prepare(t, e, cuts)
	for _, sc := range pc.Scenes {
		for _, r := range frameRuns(t, pc, cuts, sc.Index) {
			if r.step > 1.5*testkit.FilmCuts.Frame() {
				t.Errorf("cuts film: dense run %+v in scene %d", r, sc.Index)
			}
		}
	}
}

// Short states just before a cut (a bracket flashing on, a ring shrinking)
// fall between stills: every scene before a scene change gets a run
// fetching every frame of its last 0.5 s, up to where the change begins.
func TestTheLastHalfSecondOfEachSceneIsFetchedEveryFrame(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts // cuts at 2 and 4 s, 25 fps
	film := f.Path(t)
	p := prepare(t, e, film)
	for _, sc := range p.Scenes[:len(p.Scenes)-1] {
		var every []frameRun
		for _, r := range frameRuns(t, p, film, sc.Index) {
			if r.step > 0 && r.step < 1.5*f.Frame() {
				every = append(every, r)
			}
		}
		if len(every) != 1 || !near(every[0].to, sc.End, 0.0005) || !near(every[0].from, sc.End-0.5, 0.0005) || !near(every[0].step, f.Frame(), 0.0005) {
			t.Errorf("scene %d's every-frame runs %+v, want one over %.3f-%.3f a frame apart:\n%s", sc.Index, every, sc.End-0.5, sc.End, strings.Join(p.Next, "\n"))
			continue
		}
		r := every[0]
		out := testkit.JSON[framesOut](e, "frames", film, fmt.Sprint(sc.Index), "--from", fmt.Sprintf("%.3f", r.from), "--to", fmt.Sprintf("%.3f", r.to),
			"--step", strconv.FormatFloat(r.step, 'f', -1, 64))
		if n := len(out.Frames); n < 12 || n > 14 {
			t.Errorf("scene %d: %d stills over its last 0.5 s, want every frame (12 or 13)", sc.Index, n)
		}
	}
	// The last scene runs to the film's end, with no cut to miss.
	for _, r := range frameRuns(t, p, film, len(p.Scenes)) {
		if r.step > 0 {
			t.Errorf("last scene: run %+v, want no every-frame run", r)
		}
	}
	if task := readTask(t, p); !strings.Contains(task, "every frame") || !strings.Contains(task, "--sheet") {
		t.Errorf("the task file should explain the every-frame runs and the contact sheet")
	}
}

// frames --sheet tiles the run's stills into contact sheets, each still
// with its seconds printed on it, so many stills are read at a glance. The
// sheets are not citable: the stills are.
func TestFramesSheetTilesTheStillsWithTheirSeconds(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t) // scene 2 is solid blue, 2-4 s
	var out struct {
		framesOut
		Sheets []string `json:"sheets"`
	}
	e.MustRun("frames", film, "2", "--step", "0.04", "--sheet").Decode(t, &out)
	n := len(out.Frames)
	if n < 49 {
		t.Fatalf("%d stills, want every frame of 2 s", n)
	}
	per := 0
	for _, s := range out.Sheets {
		img := decodeJPEG(t, s)
		b := img.Bounds()
		if b.Dx() < 4*240 || b.Dy() < 135 {
			t.Errorf("sheet %s is %dx%d, want tiles at least 240 px wide in rows of 4 or more", s, b.Dx(), b.Dy())
		}
		// The first tile: blue in its middle, its seconds in white at its top left.
		if !blueish(img) {
			t.Errorf("sheet %s should show the blue stills", s)
		}
		white := false
		for y := 0; y < 30 && !white; y++ {
			for x := 0; x < 120 && !white; x++ {
				r, g, bl, _ := img.At(x, y).RGBA()
				white = r>>8 > 220 && g>>8 > 220 && bl>>8 > 220
			}
		}
		if !white {
			t.Errorf("sheet %s has no white label at its first tile's top left", s)
		}
		per++
	}
	if per < 2 || per > (n+24)/25+1 {
		t.Errorf("%d sheets for %d stills, want them split into sheets of about 25", per, n)
	}
	if plain := testkit.JSON[struct {
		Sheets []string `json:"sheets"`
	}](e, "frames", film, "2"); len(plain.Sheets) != 0 {
		t.Errorf("without --sheet: sheets %v, want none", plain.Sheets)
	}
}

// frames prints one line per still, and both frames and breakdown say what
// they are doing on stderr while they work.
func TestFramesPrintsOneLinePerStillAndNotesItsProgress(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	r := e.MustRun("breakdown", film)
	for _, w := range []string{"measuring", "sampling", "writing", "sound"} {
		if !strings.Contains(r.Stderr, w) {
			t.Errorf("breakdown's notes should say %q while it works:\n%s", w, r.Stderr)
		}
	}
	r = e.MustRun("frames", film, "2")
	var out framesOut
	r.Decode(t, &out)
	if len(out.Frames) < 4 {
		t.Fatalf("stills %+v, want a scene's worth", out.Frames)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	if len(lines) > len(out.Frames)+3 {
		t.Errorf("frames printed %d lines for %d stills, want one line per still:\n%s", len(lines), len(out.Frames), r.Stdout)
	}
	for _, fr := range out.Frames {
		line := fmt.Sprintf(`{"seconds": %.3f, "path": %q}`, fr.Seconds, fr.Path)
		if !strings.Contains(r.Stdout, line) {
			t.Errorf("stdout lacks the line %s:\n%s", line, r.Stdout)
		}
	}
	if !strings.Contains(r.Stderr, "writing") {
		t.Errorf("frames should note the stills it is writing:\n%s", r.Stderr)
	}
}

// frames --closer makes every run the next steps list in one command, its
// stills written a few at a time: the same stills and contact sheets as
// running the listed commands one after another, each run's sheets listed
// with it. The next steps name it before the list.
func TestFramesCloserMakesEveryListedRunAtOnce(t *testing.T) {
	film := testkit.FilmCuts.Path(t)
	one := testkit.New(t)
	p := prepare(t, one, film)
	cmds := frameCommands(p)
	if len(cmds) < 3 {
		t.Fatalf("next steps list %d frames runs, want several:\n%s", len(cmds), strings.Join(p.Next, "\n"))
	}
	closer := fmt.Sprintf("retake-video frames %s --closer", filepath.ToSlash(film))
	if next := strings.Join(p.Next, "\n"); !strings.Contains(next, closer) || strings.Index(next, closer) > strings.Index(next, cmds[0]) {
		t.Errorf("next steps should name %q before the list:\n%s", closer, next)
	}
	sheets := 0
	for _, cmd := range cmds {
		var out struct {
			Sheets []string `json:"sheets"`
		}
		one.MustRun(strings.Fields(strings.TrimPrefix(cmd, "retake-video "))...).Decode(t, &out)
		sheets += len(out.Sheets)
	}
	all := testkit.New(t)
	prepare(t, all, film)
	var got struct {
		Runs []struct {
			Run    string   `json:"run"`
			Stills int      `json:"stills"`
			Sheets []string `json:"sheets"`
		} `json:"runs"`
		Written int      `json:"written"`
		Next    []string `json:"next"`
	}
	all.MustRun("frames", film, "--closer").Decode(t, &got)
	if len(got.Runs) != len(cmds) {
		t.Fatalf("--closer made %d runs, want the %d listed: %+v", len(got.Runs), len(cmds), got.Runs)
	}
	gotSheets := 0
	for i, r := range got.Runs {
		if r.Run != cmds[i] || r.Stills == 0 || len(r.Sheets) == 0 {
			t.Errorf("run %d: %+v, want %q with its stills and sheets", i, r, cmds[i])
		}
		for _, s := range r.Sheets {
			if _, err := os.Stat(s); err != nil {
				t.Errorf("sheet %s: %v", s, err)
			}
		}
		gotSheets += len(r.Sheets)
	}
	if gotSheets != sheets {
		t.Errorf("--closer wrote %d contact sheets, the listed runs %d", gotSheets, sheets)
	}
	if !strings.Contains(strings.Join(got.Next, "\n"), "--index") {
		t.Errorf("next %q should point to frames --index", got.Next)
	}
	type idx struct {
		Stills []struct {
			Seconds float64 `json:"seconds"`
			Scene   int     `json:"scene"`
		} `json:"stills"`
	}
	a, b := testkit.JSON[idx](one, "frames", film, "--index"), testkit.JSON[idx](all, "frames", film, "--index")
	if fmt.Sprint(a.Stills) != fmt.Sprint(b.Stills) {
		t.Errorf("--closer's stills differ from the listed runs':\n%v\n%v", b.Stills, a.Stills)
	}
	// Run again: every still is there, none written.
	all.MustRun("frames", film, "--closer").Decode(t, &got)
	if got.Written != 0 {
		t.Errorf("second --closer wrote %d stills, want 0", got.Written)
	}
}
