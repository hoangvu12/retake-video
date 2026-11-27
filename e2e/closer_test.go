package e2e

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// frameRuns are the `frames` runs the next steps list for one scene: each
// run's --from and --to (0, 0 for the whole scene) and --step (0: none).
type frameRun struct{ from, to, step float64 }

func frameRuns(t *testing.T, p prepareOut, film string, scene int) []frameRun {
	t.Helper()
	re := regexp.MustCompile(regexp.QuoteMeta(fmt.Sprintf("retake-video frames %s %d", filepath.ToSlash(film), scene)) +
		`(?: --from (\d+\.\d+) --to (\d+\.\d+))?(?: --step (\d+\.\d+))?(?:,|$| one after)`)
	var out []frameRun
	for _, m := range re.FindAllStringSubmatch(strings.Join(p.Next, "\n"), -1) {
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
	if task := readTask(t, p); !strings.Contains(task, fmt.Sprintf("frames %s 2 --from %.3f --to %.3f,", filepath.ToSlash(film), plain[0].from, plain[0].to)) {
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
		if r.step > 0 {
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
			if r.step > 0 {
				t.Errorf("cuts film: dense run %+v in scene %d", r, sc.Index)
			}
		}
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
		line := fmt.Sprintf(`{"seconds": %s, "path": %q}`, strconv.FormatFloat(fr.Seconds, 'f', -1, 64), fr.Path)
		if !strings.Contains(r.Stdout, line) {
			t.Errorf("stdout lacks the line %s:\n%s", line, r.Stdout)
		}
	}
	if !strings.Contains(r.Stderr, "writing") {
		t.Errorf("frames should note the stills it is writing:\n%s", r.Stderr)
	}
}
