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
	Changing       []unseenOut    `json:"changing"`
	Scenes         []sceneOut     `json:"scenes"`
	Sound          any            `json:"sound"`
	EndCard        *endCardOut    `json:"endCard"`
	Next           []string       `json:"next"`
}

func prepare(t *testing.T, e *testkit.Env, path string) prepareOut {
	t.Helper()
	return testkit.JSON[prepareOut](e, "breakdown", path, "--full")
}

func readTask(t *testing.T, p prepareOut) string {
	t.Helper()
	b, err := os.ReadFile(p.Task)
	if err != nil {
		t.Fatalf("task file: %v", err)
	}
	return string(b)
}

// inBlip says whether a frame at s seconds shows one of the film's short
// states.
func inBlip(f testkit.Film, s float64) bool {
	return slices.ContainsFunc(f.Blips, func(b testkit.Span) bool { return s >= b.From-f.Frame()/2 && s < b.To-f.Frame()/2 })
}

// inTransition says whether a frame at s seconds lies inside one of the
// scenes' transitions.
func inTransition(p prepareOut, s float64) bool {
	return slices.ContainsFunc(p.Scenes, func(sc sceneOut) bool {
		return sc.Transition != nil && s > sc.Transition.From && s < sc.Transition.To
	})
}

// checkSampling asserts the sampling rules that hold on every film: frames in
// time order, at least 0.4 s apart (a frame on a short state or inside a
// transition may sit closer, but not under 0.1 s), one at every scene start,
// 960 px JPEGs in the film folder.
func checkSampling(t *testing.T, f testkit.Film, p prepareOut) {
	t.Helper()
	if p.State != "needs-writing" {
		t.Fatalf("state %q, want needs-writing", p.State)
	}
	if p.SampledFrames != len(p.Frames) || len(p.Frames) == 0 {
		t.Fatalf("sampledFrames %d, frames %d", p.SampledFrames, len(p.Frames))
	}
	for i, fr := range p.Frames {
		if i > 0 {
			prev := p.Frames[i-1].Seconds
			least := 0.4
			if inBlip(f, prev) || inBlip(f, fr.Seconds) || inTransition(p, prev) || inTransition(p, fr.Seconds) {
				least = 0.1
			}
			if fr.Seconds-prev < least-1e-9 {
				t.Errorf("frames at %.3f and %.3f are closer than %.1f s", prev, fr.Seconds, least)
			}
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
// output and the task file alike, each command on a line of its own.
// A film under a minute gets `frames` on every scene; a longer one on each
// unseen or changing stretch (with --from and --to), plus its first and last
// scenes for the hook and the end card.
func TestTheNextStepsNameTheScenesToRunFramesOn(t *testing.T) {
	e := testkit.New(t)
	for _, f := range []testkit.Film{testkit.FilmCuts, testkit.FilmStatic, testkit.FilmLongHold} {
		t.Run(f.Name, func(t *testing.T) {
			film := f.Path(t)
			p := prepare(t, e, film)
			// Each command on a line of its own; whole-scene runs with --sheet.
			cmds := frameCommands(p)
			q := "retake-video frames " + filepath.ToSlash(film)
			var want, not []string
			if f.Duration < 60 {
				for _, sc := range p.Scenes {
					want = append(want, fmt.Sprintf("%s %d --sheet", q, sc.Index))
				}
			} else {
				if len(p.Unseen) == 0 {
					t.Fatalf("long film has no unseen stretch: %+v", p)
				}
				last := len(p.Scenes)
				for _, u := range p.Unseen {
					for _, s := range u.Scenes {
						if s == 1 || s == last {
							continue // run whole, below
						}
						sc := p.Scenes[s-1]
						want = append(want, fmt.Sprintf("%s %d --from %.3f --to %.3f --sheet", q, s, max(u.From, sc.Start), min(u.To, sc.End)))
					}
				}
				want = append(want, q+" 1 --sheet", fmt.Sprintf("%s %d --sheet", q, last))
				not = append(not, q+" 2 --sheet")
			}
			task := readTask(t, p)
			for _, cmd := range want {
				if !slices.Contains(cmds, cmd) {
					t.Errorf("next steps should list %q on a line of its own; they list %q", cmd, cmds)
				}
				if !strings.Contains(task, "- `"+cmd+"`") {
					t.Errorf("task file should list %q", cmd)
				}
			}
			for _, cmd := range not {
				if slices.Contains(cmds, cmd) {
					t.Errorf("next steps should not list %q", cmd)
				}
			}
			// A stretch run (no --step) is not listed for a short film; every
			// run, whole scene, stretch or dense, tiles its stills in contact
			// sheets.
			for _, cmd := range cmds {
				if !strings.HasSuffix(cmd, " --sheet") {
					t.Errorf("run %q, want --sheet on every run", cmd)
				}
				if f.Duration < 60 && strings.Contains(cmd, "--from") && !strings.Contains(cmd, "--step") {
					t.Errorf("short film: stretch run %q, want whole scenes", cmd)
				}
			}
			// One combined index of every citable still, read once.
			next := strings.Join(p.Next, "\n")
			if !strings.Contains(next, "retake-video frames "+filepath.ToSlash(film)+" --index") || !strings.Contains(task, "--index") {
				t.Errorf("next steps and task file should point to frames --index:\n%s", next)
			}
			check := slices.IndexFunc(p.Next, func(s string) bool { return strings.Contains(s, "Blind re-check") })
			val := slices.IndexFunc(p.Next, func(s string) bool { return strings.HasPrefix(s, "retake-video validate") })
			if check < 0 || val < 0 || check > val {
				t.Errorf("next steps should hold the blind re-check before validate:\n%s", next)
			}
		})
	}
}

// The task file says how to measure a claim (`look` on the cited frame) and
// how the blind re-check of the claims goes, with the checker's three
// answers, for this film.
func TestTheTaskFileSaysHowToMeasureAndHowTheClaimsAreReChecked(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := prepare(t, e, film)
	task := readTask(t, p)
	for _, s := range []string{
		"retake-video look " + filepath.ToSlash(film) + " <seconds>",
		"--crop",
		"--grid",
		"## Blind re-check",
		"confirmed",
		"contradicted",
		"not visible",
	} {
		if !strings.Contains(task, s) {
			t.Errorf("task file lacks %q", s)
		}
	}
	// The checker's brief is the skill's, word for word.
	skill, err := os.ReadFile(filepath.Join(skillsDir(t), "breakdown", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(strings.ReplaceAll(string(skill), "\r\n", "\n"), "### The checker's brief\n\n```text\n")
	brief, _, ok2 := strings.Cut(after, "```")
	if !ok || !ok2 {
		t.Fatal("SKILL.md has no ```text block under ### The checker's brief")
	}
	if !strings.Contains(task, brief) {
		t.Errorf("task file lacks the skill's checker brief:\n%s", brief)
	}
	// Round 9: the skill's own steps carry the same rules as the task file.
	for _, s := range []string{
		"in the background",
		"re-open that still yourself",
		"centred once complete",
		"the last still where it still reads",
		"from the change's start to its end",
		"one full-resolution `look` crop",
		"after your last `claims --sent`",
		"over about 90 s",
		"(the folder task.md is in)",
		"--ground '#",
	} {
		if !strings.Contains(string(skill), s) {
			t.Errorf("SKILL.md lacks %q", s)
		}
	}
}

// The task file states the writing rules from round 4's judging: an
// uncertain scene change is said to be uncertain, a clipped look box gives
// no size, glowing type is measured on one clean capital, a rejected text is
// corrected rather than dropped, changing text is quoted at its last legible
// state, a "when" is bracketed by stills, a held emblem alone is an end card,
// borrow ideas claim only what the stills show, and acts start at chapter
// cards only when there are two or more.
func TestTheTaskFileStatesTheWritingRulesForUncertainKindsSizesTextTimingEndCardsBorrowIdeasAndActs(t *testing.T) {
	e := testkit.New(t)
	p := prepare(t, e, testkit.FilmCuts.Path(t))
	task := readTask(t, p)
	for _, s := range []string{
		`say "uncertain"`,
		"never name a kind the table doesn't give",
		"never quote a size from a clipped box",
		"a single clean capital",
		"the smaller of two readings",
		"correct it to what the still shows; never drop it",
		"(never completes)",
		"between a and b s",
		"by a s",
		"a held emblem or logo alone, even without words, is `present: true`",
		"no counts or mechanisms the stills don't prove",
		"two or more chapter or title cards",
		"Fetch a still for every time it lists as unresolved",
		// Round 5: camera layer and unclear rows, a push or pull checked with
		// look, scale changes, every named time shown, fade-ins, coverage,
		// mixed-case heights, the first title's size, a moving wordmark, the
		// checker given claims.md by path.
		"At an unclear row claim no camera move",
		// Round 7: a measured push or pull stands with its factor; a layer,
		// pan or tilt is checked with look at both ends; typing on is not
		// word by word; the changed claims go to the checker, then --sent.
		"you needn't size its subject with `look`",
		"only after you check it with `look` at its `from` and at its `to`",
		"usually a few letters at a time",
		"never left out as texture or too small",
		"--changed`, which writes `claims-changed.md`",
		" --sent`",
		"Word a `scale` change",
		"every time named in a sentence",
		"the first still where it is fully there",
		"every visible change of state",
		"ascender to baseline",
		"the first main title always",
		"a wordmark seen only while the camera still moves",
		"the claims list pasted or its full path",
		// Round 9: the checker runs in the background and every list is
		// marked sent at once; a checker's contradiction is re-opened before
		// the draft changes; typed centred lines; changing text from the
		// last still where it still reads; long text from one full-size crop; the
		// checker's unfinished:, long quote: and already-quoted lines.
		"in the background",
		"re-open that still yourself",
		"centred once complete",
		"the last still where it still reads",
		"from the change's start to its end",
		"one full-resolution `look` crop",
		`the stills its "unfinished:" line lists`,
		"(the folder task.md is in)",
		"--ground '#",
		`Under a "long quote:" line`,
		"Already quoted in this beat, don't check",
		"after your last `claims --sent`",
	} {
		if !strings.Contains(task, s) {
			t.Errorf("task file lacks %q", s)
		}
	}
}

func TestTheTaskFileListsTheChangingStretchesAndTheirScenesToLookCloserAt(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmBuild.Path(t)
	p := prepare(t, e, film)
	if len(p.Changing) == 0 {
		t.Fatalf("no changing stretch measured on %s; frames %v", testkit.FilmBuild.Name, p.Frames)
	}
	task := readTask(t, p)
	next := strings.Join(p.Next, "\n")
	for _, c := range p.Changing {
		row := fmt.Sprintf("| %.3f | %.3f | %d |", c.From, c.To, c.Scenes[0])
		if !strings.Contains(task, row) {
			t.Errorf("task file should list the changing stretch %s:\n%s", row, task)
		}
		cmd := fmt.Sprintf("retake-video frames %s %d", filepath.ToSlash(film), c.Scenes[0])
		if !strings.Contains(next, cmd) {
			t.Errorf("next steps should say %q:\n%s", cmd, next)
		}
	}
	if strings.Contains(task, "None measured") {
		t.Errorf("task file says no changing stretch was measured")
	}
}

func TestPreparingAgainReusesTheSampledFrames(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmCuts
	first := prepare(t, e, f.Path(t))
	st, _ := os.Stat(first.Frames[1].Path)
	r := e.MustRun("breakdown", f.Path(t), "--full")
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
			results[i] = e.Run("breakdown", path, "--full")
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
	for _, f := range []testkit.Film{testkit.FilmTitleCard, testkit.FilmEndCard, testkit.FilmTyping} {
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

func TestATypedTitleIsSampledOnceItIsAllInNotMidWord(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmTyping
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	r := f.Reveals[0]
	for _, fr := range p.Frames {
		if fr.Seconds > r.From+f.Frame()/2 && fr.Seconds < r.To-f.Frame()/2 {
			t.Errorf("frame at %.3f shows the title half typed (%.2f-%.2f s); frames %v", fr.Seconds, r.From, r.To, p.Frames)
		}
	}
}

func TestThingsArrivingFasterThanFramesAreSampledAreMarkedChanging(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmBuild
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	b := f.Builds[0]
	var hit []unseenOut
	for _, c := range p.Changing {
		if c.From <= b.From+f.Frame() && c.To >= b.To-f.Frame() {
			hit = append(hit, c)
		}
	}
	if len(hit) != 1 || !slices.Equal(hit[0].Scenes, []int{1}) {
		t.Fatalf("changing %+v, want one stretch over the squares arriving %.1f-%.1f s, in scene 1; frames %v", p.Changing, b.From, b.To, p.Frames)
	}
	// It runs between sampled frames (or the film's ends).
	for _, s := range []float64{hit[0].From, hit[0].To} {
		if s != 0 && s != p.Video.DurationSeconds && !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return fr.Seconds == s }) {
			t.Errorf("changing %+v does not end on a sampled frame; frames %v", hit[0], p.Frames)
		}
	}
	var sampled struct {
		Changing []unseenOut `json:"changing"`
	}
	raw, err := os.ReadFile(p.Sampled)
	if err != nil {
		t.Fatal(err)
	}
	r := testkit.Result{Stdout: string(raw)}
	r.Decode(t, &sampled)
	if !slices.EqualFunc(sampled.Changing, p.Changing, func(a, b unseenOut) bool {
		return a.From == b.From && a.To == b.To && slices.Equal(a.Scenes, b.Scenes)
	}) {
		t.Errorf("sampled.json lists changing %+v, output %+v", sampled.Changing, p.Changing)
	}
}

// Text typing on is changing, on a still ground or under a drifting camera:
// the changing stretches cover the typing, and nothing after it.
func TestTextTypingOnIsMarkedChangingEvenUnderADriftingCamera(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmTyping, testkit.FilmDriftTyping} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), f.Path(t))
			r := f.Reveals[0]
			for s := r.From + 0.1; s < r.To-0.1; s += 0.04 {
				if !slices.ContainsFunc(p.Changing, func(c unseenOut) bool { return c.From <= s && s <= c.To }) {
					t.Errorf("changing %+v leaves %.2f s of the typing %.2f-%.2f out; frames %v", p.Changing, s, r.From, r.To, p.Frames)
					break
				}
			}
			for _, c := range p.Changing {
				if c.From > r.To-0.05 || c.To < r.From+0.05 {
					t.Errorf("changing %+v lies outside the typing %.2f-%.2f", c, r.From, r.To)
				}
			}
		})
	}
}

// Shapes turning or pulsing change all the time, but nothing arrives and
// stays: no changing stretch. Nor does a camera moving over one picture.
func TestTurningOrPulsingShapesAndCameraMovesAreNotChanging(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmTurn, testkit.FilmPulse, testkit.FilmPan} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), f.Path(t))
			if len(p.Changing) != 0 {
				t.Errorf("changing %+v, want none; frames %v", p.Changing, p.Frames)
			}
		})
	}
}

func TestFilmsThatOnlyCutOrHoldHaveNothingChanging(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmCuts, testkit.FilmStatic, testkit.FilmEndCard} {
		t.Run(f.Name, func(t *testing.T) {
			p := prepare(t, testkit.New(t), f.Path(t))
			if p.Changing == nil || len(p.Changing) != 0 {
				t.Errorf("changing %+v, want an empty list; frames %v", p.Changing, p.Frames)
			}
		})
	}
}

func TestAStateShownForTwoFramesBeforeACutIsSampled(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmBlip
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	b := f.Blips[0]
	if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return inBlip(f, fr.Seconds) }) {
		t.Errorf("no sampled frame shows the box flashing up at %.2f-%.2f s; frames %v", b.From, b.To, p.Frames)
	}
}

// A state shown for the last few frames before a cut, which the cut ends,
// gets a frame of its own.
func TestAStateChangedJustBeforeACutIsSampled(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmLastState
	p := prepare(t, e, f.Path(t))
	checkSampling(t, f, p)
	b := f.Blips[0]
	if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return inBlip(f, fr.Seconds) }) {
		t.Errorf("no sampled frame shows the box snapped small at %.2f-%.2f s; frames %v", b.From, b.To, p.Frames)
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
	// 0.9 a second of 6 s would be 5; the lower bound is 8. The frame inside
	// the whip is a short state, which may go past it.
	inWhip := slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool {
		return fr.Seconds > f.Whips[0].From && fr.Seconds < f.Whips[0].To
	})
	if len(p.Frames) != 9 || !inWhip {
		t.Errorf("%d frames %v, want the lower bound, 8, and one inside the whip", len(p.Frames), p.Frames)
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

// Without --full, preparing prints a short summary: the frame list stays in
// the task file and sampled.json, each scene gives its frame count, and the
// sound only its summary.
func TestBreakdownPrintsACompactSummaryAndFullPrintsEverything(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmLong
	path := f.Path(t)
	r := e.MustRun("breakdown", path)
	var raw map[string]any
	r.Decode(t, &raw)
	for _, k := range []string{"state", "task", "draft", "folder", "sampled", "summaryOpening", "sampledFrames", "sceneCount", "scenes", "unseen", "changing", "palette", "sound", "next"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("compact output lacks %q", k)
		}
	}
	if _, ok := raw["frames"]; ok {
		t.Errorf("compact output lists the frames; they belong in the task file")
	}
	var p struct {
		SampledFrames int `json:"sampledFrames"`
		Task          string
		Scenes        []struct {
			Index  int `json:"index"`
			Frames int `json:"frames"`
		} `json:"scenes"`
		Sound map[string]any `json:"sound"`
	}
	r.Decode(t, &p)
	total := 0
	for _, s := range p.Scenes {
		total += s.Frames
	}
	if len(p.Scenes) != 4 || total != p.SampledFrames || p.SampledFrames == 0 {
		t.Errorf("scenes %+v hold %d frames, sampled %d; want 4 scenes counting every frame", p.Scenes, total, p.SampledFrames)
	}
	if _, ok := p.Sound["hits"]; ok {
		t.Errorf("compact sound %v lists every hit; the task file has them", p.Sound)
	}
	full := prepare(t, e, path)
	if len(full.Frames) != p.SampledFrames {
		t.Errorf("--full lists %d frames, compact says %d", len(full.Frames), p.SampledFrames)
	}
	if len(r.Stdout) >= len(e.MustRun("breakdown", path, "--full").Stdout)/2 {
		t.Errorf("compact output is %d bytes, not much shorter than --full", len(r.Stdout))
	}
}

func TestBreakdownTakesOneFilm(t *testing.T) {
	e := testkit.New(t)
	if r := e.Run("breakdown"); r.Code != 1 {
		t.Errorf("exit %d, want 1", r.Code)
	}
}
