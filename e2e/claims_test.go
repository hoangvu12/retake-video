package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type claimsOut struct {
	Claims string `json:"claims"`
	Count  int    `json:"count"`
	// Changed is how many claims are new or changed since the last run;
	// ChangedClaims the file listing only them (with --changed).
	Changed       int    `json:"changed"`
	ChangedClaims string `json:"changedClaims"`
	// Unresolved are the cited times no still on disk shows.
	Unresolved []float64 `json:"unresolved"`
	Next       []string  `json:"next"`
}

// claimLines splits claims.md into its numbered claims: each claim's
// heading and line (heading + " | " + line, the number dropped) with the
// still paths listed under its heading. A heading whose stills are "the same
// stills as above" has the stills of the heading before it.
func claimLines(t *testing.T, md string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	var head string
	var stills, prev []string
	num := regexp.MustCompile(`^\d+\. `)
	folder := regexp.MustCompile("Still paths are relative to the film folder `([^`]+)`").FindStringSubmatch(md)
	if folder == nil {
		t.Fatalf("claims.md names no film folder for its still paths:\n%s", md)
	}
	for _, l := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(l, "### "):
			head, prev, stills = strings.TrimPrefix(l, "### "), stills, []string{}
		case strings.HasPrefix(l, "#"):
			head = ""
		case head != "" && l == "- (the same stills as above)":
			stills = prev
		case head != "" && strings.HasPrefix(l, "- ("):
			stills = append(stills, strings.TrimPrefix(l, "- "))
		case head != "" && strings.HasPrefix(l, "- "):
			p, _, _ := strings.Cut(strings.TrimPrefix(l, "- "), " (") // a still's mark (clipped, full frame for a crop, in a dissolve)
			if filepath.IsAbs(p) {
				t.Errorf("still %s should be relative to the film folder %s", p, folder[1])
			}
			stills = append(stills, filepath.Join(folder[1], p))
		case head != "" && num.MatchString(l):
			out[head+" | "+num.ReplaceAllString(l, "")] = stills
		}
	}
	return out
}

// numbered maps each claim's line (number dropped) to its number.
func numbered(md string) map[string]string {
	out := map[string]string{}
	num := regexp.MustCompile(`^(\d+)\. (.*)$`)
	for _, l := range strings.Split(md, "\n") {
		if m := num.FindStringSubmatch(l); m != nil {
			out[m[2]] = m[1]
		}
	}
	return out
}

// claimWith is the claim line holding text, and its stills.
func claimWith(t *testing.T, claims map[string][]string, text string) (string, []string) {
	t.Helper()
	for l, stills := range claims {
		if strings.Contains(l, text) {
			return l, stills
		}
	}
	t.Fatalf("no claim holds %q; claims %v", text, claims)
	return "", nil
}

// `claims` writes every sentence of the draft's judgement, word for word,
// one numbered line each with the full paths of the stills it cites
// (sampled, fetched with frames, or from look), and the measured scene
// changes in a block of their own that the checker does not judge.
func TestClaimsListsEverySentenceWithTheStillsItCites(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	bd := d["breakdown"].(map[string]any)
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	// A look crop at the first frame, cited for the type.
	lk := testkit.JSON[lookOut](e, "look", film, fmt.Sprintf("%.3f", first), "--crop", "0,0,100,100")
	bd["summary"] = p.SummaryOpening + " A test pattern cuts to blue. Then it cuts to bars, e.g. SMPTE bars. The bars land at 4.000 s. They hold."
	bd["hook"].(map[string]any)["whyItHolds"] = "It moves from the first frame. Nothing else does."
	bd["typeTreatment"] = map[string]any{"description": "There is no type at all.", "at": []any{first}}
	beatAt(d, 1)["onScreenText"] = "BLUE; NOW"
	// A full stop inside a quote ends no sentence.
	bd["colourAndGround"].(map[string]any)["description"] = "Saturated test colours. The words 'Get access. Now.' sit under it. It reads \"timeless. A studio\" at the top."
	writeDraft(t, p, d)

	out := testkit.JSON[claimsOut](e, "claims", film)
	if out.Claims != filepath.Join(p.Folder, "claims.md") || len(out.Unresolved) != 0 {
		t.Fatalf("claims output %+v, want claims.md in %s and every cited time resolved", out, p.Folder)
	}
	b, err := os.ReadFile(out.Claims)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	claims := claimLines(t, md)
	if out.Count != len(claims) {
		t.Errorf("count %d, but claims.md numbers %d claims", out.Count, len(claims))
	}
	stillOf := func(sec float64) string {
		for _, fr := range p.Frames {
			if fr.Seconds == sec {
				return fr.Path
			}
		}
		t.Fatalf("no sampled frame at %.3f", sec)
		return ""
	}
	// Each sentence on its own line, word for word, with its stills.
	for _, tc := range []struct {
		text   string
		stills []string
	}{
		{"A test pattern cuts to blue.", []string{stillOf(first), stillOf(last)}},
		{"Then it cuts to bars, e.g. SMPTE bars.", []string{stillOf(first), stillOf(last)}},
		// A full stop after "s" that follows a number ends the sentence.
		{"The bars land at 4.000 s.", []string{stillOf(first), stillOf(last)}},
		{"They hold.", []string{stillOf(first), stillOf(last)}},
		{"It moves from the first frame.", []string{stillOf(first)}},
		{"Nothing else does.", []string{stillOf(first)}},
		{"a moving test pattern", []string{stillOf(first)}},
		{"There is no type at all.", []string{stillOf(first), lk.Path}},
		{`"BLUE"`, nil},
		{`"NOW"`, nil},
		{"feature-tour", []string{stillOf(first), stillOf(last)}},
		{"three held pictures", nil},
		{"Saturated test colours.", nil},
		{"The words 'Get access. Now.' sit under it.", nil},
		{"It reads \"timeless. A studio\" at the top.", nil},
		{"the film ends on bars", []string{stillOf(last)}},
		{"hold each picture for 2 s", []string{stillOf(first)}},
		{"Pattern", nil},
		{"Colour", nil},
		{"claim", nil},
	} {
		line, stills := claimWith(t, claims, tc.text)
		if len(stills) == 0 {
			t.Errorf("claim %q lists no stills", line)
		}
		for _, s := range tc.stills {
			if !slices.Contains(stills, s) {
				t.Errorf("claim %q lists stills %v, want %s among them", line, stills, s)
			}
		}
	}
	if line, _ := claimWith(t, claims, "`present`"); !strings.Contains(line, "breakdown.endCard") || !strings.Contains(line, "false") {
		t.Errorf("end card claim %q should say present is false", line)
	}
	for line := range claims {
		if strings.Contains(line, "4.000 s. They") {
			t.Errorf("claim %q holds two sentences", line)
		}
	}
	// The measured opening and the scene changes are context, not claims.
	if _, ok := claims[p.SummaryOpening]; ok || strings.Count(md, p.SummaryOpening) != 1 {
		t.Errorf("the measured opening should appear once, outside the numbered claims:\n%s", md)
	}
	i := strings.Index(md, "Measured, don't check")
	if i < 0 {
		t.Fatalf("claims.md lacks the measured block:\n%s", md)
	}
	for _, sc := range p.Scenes[1:] {
		if row := fmt.Sprintf("| %d | %.3f | %s |", sc.Index, sc.Start, sc.Transition.Kind); !strings.Contains(md[i:], row) {
			t.Errorf("measured block lacks scene %d's row %q:\n%s", sc.Index, row, md[i:])
		}
	}
	// So is the camera's measured motion, which a claim may take from the
	// task file's camera table.
	rows := 0
	for _, sc := range p.Scenes {
		for _, c := range sc.Camera {
			rows++
			if row := fmt.Sprintf("| %d | %.3f | %.3f | %s | %.1f ", sc.Index, c.From, c.To, c.Move, c.Amount); !strings.Contains(md[i:], row) {
				t.Errorf("measured block lacks the camera row %q:\n%s", row, md[i:])
			}
		}
	}
	if rows == 0 {
		t.Fatalf("the cuts film's scenes list no camera motion: %+v", p.Scenes)
	}
}

// A cited time no still shows is listed as unresolved, and claims.md says so
// under the claim.
func TestClaimsNamesACitedTimeWithNoStill(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	d["breakdown"].(map[string]any)["borrow"] = []any{map[string]any{"idea": "cut on the beat", "at": []any{1.111}}}
	writeDraft(t, p, d)
	out := testkit.JSON[claimsOut](e, "claims", film)
	if len(out.Unresolved) != 1 || out.Unresolved[0] != 1.111 {
		t.Fatalf("unresolved %v, want [1.111]", out.Unresolved)
	}
	b, _ := os.ReadFile(out.Claims)
	_, stills := claimWith(t, claimLines(t, string(b)), "cut on the beat")
	if len(stills) != 1 || !strings.Contains(stills[0], "1.111") || !strings.Contains(stills[0], "no still") {
		t.Errorf("stills under the claim %v, want one line saying no still shows 1.111", stills)
	}
}

// claimsMD runs claims (with args) and returns its output and claims.md.
func claimsMD(t *testing.T, e *testkit.Env, film string, args ...string) (claimsOut, string) {
	t.Helper()
	out := testkit.JSON[claimsOut](e, append([]string{"claims", film}, args...)...)
	b, err := os.ReadFile(out.Claims)
	if err != nil {
		t.Fatal(err)
	}
	return out, string(b)
}

// A claim saying "between a and b s" lists the stills at a and at b right
// under it, so the checker states what each end shows; and each beat with
// on-screen text asks the checker, after its last text, for the legible
// text its stills show that no quote of the beat gives ("unquoted: …").
func TestClaimsListsTheEndsOfABetweenAndAsksForUnquotedText(t *testing.T) {
	e, film, p, d := preparedCuts(t) // scenes at 0, 2, 4 s; beat 1 shows BLUE
	before := -1.0
	var beforePath, startPath string
	for _, fr := range p.Frames {
		if fr.Seconds < 2-0.0005 {
			before, beforePath = fr.Seconds, fr.Path
		}
		if fr.Seconds == 2 {
			startPath = fr.Path
		}
	}
	if before <= 0 || startPath == "" {
		t.Fatalf("frames %v: want one before 2.000 and one at it", p.Frames)
	}
	shot := fmt.Sprintf("The blue comes in between %.3f and 2.000 s.", before)
	beatAt(d, 1)["shot"] = shot + " It holds."
	beatAt(d, 1)["at"] = []any{before, 2.0}
	beatAt(d, 1)["onScreenText"] = "BLUE; FIELD"
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	lines := strings.Split(md, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, shot) })
	if at < 0 || at+2 >= len(lines) {
		t.Fatalf("no claim line ending %q in:\n%s", shot, md)
	}
	a, b := lines[at+1], lines[at+2]
	if !strings.HasPrefix(a, "   - ") || !strings.Contains(a, fmt.Sprintf("%.3f s", before)) || !strings.Contains(a, filepath.Base(beforePath)) ||
		!strings.HasPrefix(b, "   - ") || !strings.Contains(b, "2.000 s") || !strings.Contains(b, filepath.Base(startPath)) {
		t.Errorf("under the between claim:\n%s\n%s\nwant the stills at %.3f and 2.000 s", a, b, before)
	}
	if !strings.Contains(md, "between a and b") || !strings.Contains(md, "each end shows") {
		t.Errorf("claims.md's header should say the ends of a between claim are listed for the checker to say what each shows")
	}
	// "It holds." names no between: nothing under it.
	if hold := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, "It holds.") }); strings.HasPrefix(lines[hold+1], "   - ") {
		t.Errorf("a claim with no between has lines under it: %q", lines[hold+1])
	}
	// The unquoted ask comes once per beat with text, after its last quote.
	last := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "FIELD"`) })
	first := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "BLUE"`) })
	if last < 0 || first < 0 || !strings.Contains(lines[last+1], "unquoted:") || strings.Contains(lines[first+1], "unquoted:") {
		t.Errorf("the unquoted ask should follow FIELD, the beat's last quote, only:\n%s\n%s\n%s", lines[first], lines[last], lines[last+1])
	}
	n := numbered(md)[fmt.Sprintf("`onScreenText`: on screen: %q", "FIELD")]
	if !strings.Contains(lines[last+1], n+": unquoted:") {
		t.Errorf("the ask %q should give the answer line %s: unquoted: …", lines[last+1], n)
	}
	if !strings.Contains(md, "unquoted:") || strings.Count(md, "unquoted:") < 2 {
		t.Errorf("claims.md should explain the unquoted answer in its header and ask it per beat")
	}
	// The checker's brief asks for both.
	task := readTask(t, p)
	for _, w := range []string{"unquoted:", "at a:", "at b:"} {
		if !strings.Contains(task, w) {
			t.Errorf("the task file's checker brief should ask for %q", w)
		}
	}
}

// Every time a claim names that its field cites is listed right under the
// claim with its stills, however its decimals are written (0.25, 0.250,
// 0.2500 all name the still 0000.250.jpg): the checker reads a claim's own
// lines as its stills, so a named time left out there reads as "not visible".
func TestClaimsListsTheStillsOfEveryTimeAClaimNames(t *testing.T) {
	e, film, p, d := preparedCuts(t) // scenes at 0, 2, 4 s
	got := fetched(t, e, film, 2)    // 2.000, 2.250, 2.500, …
	if len(got) < 3 {
		t.Fatalf("fetched %v, want stills a quarter second apart", got)
	}
	a, b := got[1], got[2] // 2.250, 2.500
	name := func(x float64) string { return fmt.Sprintf("%08.3f.jpg", x) }
	for _, form := range []string{"%.2f", "%.3f", "%.4f"} {
		shot := fmt.Sprintf("The blue is plain at "+form+" s; it is still blue between 2.000 and %.3f s.", a, b)
		beatAt(d, 1)["shot"], beatAt(d, 1)["at"] = shot, []any{2.0, a, b}
		writeDraft(t, p, d)
		_, md := claimsMD(t, e, film)
		lines := strings.Split(md, "\n")
		at := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, shot) })
		if at < 0 {
			t.Fatalf("no claim line ending %q in:\n%s", shot, md)
		}
		var under []string
		for _, l := range lines[at+1:] {
			if !strings.HasPrefix(l, "   - ") {
				break
			}
			under = append(under, l)
		}
		for _, want := range []struct {
			t    float64
			file string
		}{{2, name(2)}, {a, name(a)}, {b, name(b)}} {
			if !slices.ContainsFunc(under, func(l string) bool {
				return strings.Contains(l, fmt.Sprintf("at %.3f s:", want.t)) && strings.Contains(l, want.file)
			}) {
				t.Errorf("%s: lines under the claim %q, want one at %.3f s naming %s", form, under, want.t, want.file)
			}
		}
	}
}

// A field's stills are listed once, under the field, however many
// sentences it holds: not again under every sentence.
func TestClaimsListsAFieldsStillsOnceUnderTheField(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue holds. It fills the frame. Nothing moves."
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	claims := claimLines(t, md)
	var still string
	for _, s := range beatAt(d, 1)["at"].([]any) {
		for _, fr := range p.Frames {
			if fr.Seconds == s.(float64) {
				still = fr.Path
			}
		}
	}
	for _, s := range []string{"The blue holds.", "It fills the frame.", "Nothing moves.", `on screen: "BLUE"`} {
		line, stills := claimWith(t, claims, s)
		if !strings.Contains(line, "breakdown.beats[1]") || !slices.Contains(stills, still) {
			t.Errorf("claim %q has stills %v, want it under beats[1] with %s", line, stills, still)
		}
	}
	section := md[strings.Index(md, "### breakdown.beats[1]"):]
	section = section[:strings.Index(section[4:], "###")+4]
	if n := strings.Count(section, filepath.Base(still)); n != 1 {
		t.Errorf("beats[1]'s still %s is listed %d times in its section, want once:\n%s", still, n, section)
	}
}

// For each cited second, a claim gets its still (sampled or fetched with
// frames) and the look images of it still in use: the latest crop of each
// place, a crop clipped both across and down too (no size stands on it, but
// its text reads), the latest grid, and no plain full frame where a still
// shows it already. A second only a clipped look shows keeps that look.
func TestClaimsAttachesOnlyTheLookImagesStillInUse(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmColours.Path(t)
	p := prepare(t, e, film)
	var at float64 = -1
	for _, fr := range p.Frames {
		if fr.Seconds >= 3 && at < 0 {
			at = fr.Seconds
		}
	}
	if at < 0 {
		t.Fatalf("no sampled frame on the blue: %v", p.Frames)
	}
	sec := fmt.Sprintf("%.3f", at)
	look := func(args ...string) string {
		return testkit.JSON[lookOut](e, append([]string{"look", film, sec}, args...)...).Path
	}
	clipped := look("--crop", "25,25,50,50")                     // clipped left and top: no size stands
	early := look("--crop", "0,0,90,90")                         // whole, then cropped again closer
	late := look("--crop", "0,0,85,85")                          // the same place, later
	sides := look("--crop", "10,0,20,75", "--ground", "#2050c0") // clipped only at the sides: its height stands
	fullGrid := look("--grid")                                   // a grid, then another
	cropGrid := look("--crop", "0,0,75,75", "--grid")
	full := look()                                                                  // the plain frame: the sampled still shows it
	lone := testkit.JSON[lookOut](e, "look", film, "5.52", "--crop", "25,25,50,50") // only a clipped look shows 5.52

	d := oneBeatDraft(p)
	d["breakdown"].(map[string]any)["typeTreatment"] = map[string]any{"description": "A white box.", "at": []any{at, lone.Seconds}}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	_, stills := claimWith(t, claimLines(t, md), "A white box.")
	var sampled string
	for _, fr := range p.Frames {
		if fr.Seconds == at {
			sampled = fr.Path
		}
	}
	for _, s := range []string{sampled, late, sides, cropGrid, lone.Path, clipped} {
		if !slices.Contains(stills, s) {
			t.Errorf("stills %v should hold %s", stills, s)
		}
	}
	for _, s := range []string{early, fullGrid, full} {
		if slices.Contains(stills, s) {
			t.Errorf("stills %v should not hold %s", stills, s)
		}
	}
}

// A clipped look crop still shows text: it is listed (marked clipped, for
// sizes), and a long quote is compared against every crop of its times that
// holds content, newest first, never an empty one. A time only crops show
// gets its full frame too, written into the film folder by claims.
func TestClaimsListsClippedCropsAndAFullFrameForATimeOnlyCropsShow(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmPillText.Path(t) // a white pill 150-200 px down a 640x360 frame, dark type inside
	p := prepare(t, e, film)
	at := p.Frames[len(p.Frames)/2].Seconds
	sec := fmt.Sprintf("%.3f", at)
	look := func(t0 string, args ...string) lookOut {
		return testkit.JSON[lookOut](e, append([]string{"look", film, t0}, args...)...)
	}
	wide := look(sec, "--crop", "10,35,80,30")   // the whole pill
	narrow := look(sec, "--crop", "20,40,20,20") // inside the pill, through the type: clipped
	empty := look(sec, "--crop", "0,0,10,10")    // the grey ground: nothing in it
	if narrow.Content == nil || len(narrow.Content.Clipped) == 0 || empty.Content != nil {
		t.Fatalf("narrow %+v, empty %+v: want the narrow crop clipped and the corner empty", narrow.Content, empty.Content)
	}
	// A frame no sampled still shows, seen only through a crop.
	lone := -1.0
	for k := 1; k < 75; k++ {
		x := float64(k) / 25
		if !slices.ContainsFunc(p.Frames, func(f sampledFrame) bool { return near(f.Seconds, x, 0.02) }) {
			lone = x
			break
		}
	}
	if lone < 0 {
		t.Fatalf("every frame is sampled: %+v", p.Frames)
	}
	loneCrop := look(fmt.Sprintf("%.3f", lone), "--crop", "10,35,80,30")

	d := oneBeatDraft(p)
	long := "Everyone deserves beautiful type everywhere they look and every single day of the week"
	beatAt(d, 0)["onScreenText"] = long
	beatAt(d, 0)["at"] = []any{at, loneCrop.Seconds}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	_, stills := claimWith(t, claimLines(t, md), `on screen: "`+long+`"`)
	if !slices.Contains(stills, narrow.Path) {
		t.Errorf("stills %v should hold the clipped crop %s", stills, narrow.Path)
	}
	lines := strings.Split(md, "\n")
	mark := slices.IndexFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, "- ") && strings.Contains(l, filepath.Base(narrow.Path))
	})
	if mark < 0 || !strings.Contains(lines[mark], "clipped") {
		t.Errorf("the clipped crop's line should say it is clipped: %q", lines[max(mark, 0)])
	}
	// The full frame of the time only a crop shows.
	full := slices.IndexFunc(stills, func(s string) bool {
		b := filepath.Base(s)
		return strings.HasPrefix(b, fmt.Sprintf("%08.3f", loneCrop.Seconds)) && !strings.Contains(b, "_crop-") && !strings.Contains(b, "_grid")
	})
	if full < 0 {
		t.Fatalf("stills %v should hold a full frame of %.3f s, which only a crop showed", stills, loneCrop.Seconds)
	}
	if _, err := os.Stat(stills[full]); err != nil {
		t.Errorf("the full frame %s should be on disk: %v", stills[full], err)
	}
	// It is listed with the crop it backs, so the checker counts it as cited
	// by that crop.
	backs := slices.IndexFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, "- ") && strings.Contains(l, filepath.Base(stills[full])+" ")
	})
	if backs < 0 || !strings.Contains(lines[backs], "full frame for crop") || !strings.Contains(lines[backs], filepath.Base(loneCrop.Path)) {
		t.Errorf("the full frame's line %q should say it is the full frame for crop %s", lines[max(backs, 0)], filepath.Base(loneCrop.Path))
	}
	for _, brief := range []string{readTask(t, p), md} {
		if !strings.Contains(brief, "full frame for crop") {
			t.Errorf("the checker's brief and claims.md should say a full frame for a crop counts as cited by that crop")
		}
	}
	// The long quote: the crops holding content, newest first, not the empty one.
	q := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "`+long+`"`) })
	ask := ""
	for _, l := range lines[q+1:] {
		if strings.Contains(l, "long quote:") {
			ask = l
			break
		}
	}
	iw, in, il := strings.Index(ask, filepath.Base(wide.Path)), strings.Index(ask, filepath.Base(narrow.Path)), strings.Index(ask, filepath.Base(loneCrop.Path))
	if iw < 0 || in < 0 || il < 0 || il > in || in > iw || strings.Contains(ask, filepath.Base(empty.Path)) {
		t.Errorf("long quote line %q: want the crops with content newest first (%s, %s, %s), not the empty %s",
			ask, filepath.Base(loneCrop.Path), filepath.Base(narrow.Path), filepath.Base(wide.Path), filepath.Base(empty.Path))
	}
}

// A look taken with both --crop and --grid is listed for the claims citing
// its time: a grid measures positions, so a crop clipped across and down
// (no size stands on it) keeps its grid, and a crop grid and a whole-frame
// grid of other places are both in use.
func TestClaimsListsALookTakenWithACropAndAGrid(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmColours.Path(t)
	p := prepare(t, e, film)
	var at float64 = -1
	for _, fr := range p.Frames {
		if fr.Seconds >= 3 && at < 0 {
			at = fr.Seconds
		}
	}
	sec := fmt.Sprintf("%.3f", at)
	look := func(args ...string) string {
		return testkit.JSON[lookOut](e, append([]string{"look", film, sec}, args...)...).Path
	}
	clippedGrid := look("--crop", "25,25,50,50", "--grid") // clipped left and top
	fullGrid := look("--grid")
	cornerGrid := look("--crop", "80,30,20,40", "--grid") // at the right edge, apart from most of the frame
	d := oneBeatDraft(p)
	d["breakdown"].(map[string]any)["typeTreatment"] = map[string]any{"description": "A white box.", "at": []any{at}}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	_, stills := claimWith(t, claimLines(t, md), "A white box.")
	for _, s := range []string{fullGrid, cornerGrid} {
		if !slices.Contains(stills, s) {
			t.Errorf("stills %v should hold the grid look %s", stills, s)
		}
	}
	// The clipped crop grid overlaps the later whole-frame grid by less than
	// half: a place of its own.
	if !slices.Contains(stills, clippedGrid) {
		t.Errorf("stills %v should hold the clipped crop grid %s", stills, clippedGrid)
	}
}

// The measured sound and palette are in the measured block, so a claim
// about the sound or a colour is judged against them.
func TestClaimsListsTheMeasuredSoundAndPalette(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmSound // hits at 0.5, 1.5, 3 and 5 s; silence 3.5-4.5 s
	film := f.Path(t)
	full := testkit.JSON[struct {
		Palette struct {
			Colours []colourOut `json:"colours"`
		} `json:"palette"`
	}](e, "breakdown", film, "--full")
	p := prepare(t, e, film)
	writeDraft(t, p, oneBeatDraft(p))
	_, md := claimsMD(t, e, film)
	block := md[strings.Index(md, "Measured, don't check"):]
	hits := regexp.MustCompile(`(?m)^- Hits[^:]*: (.*)$`).FindStringSubmatch(block)
	if hits == nil {
		t.Fatalf("measured block lists no hits:\n%s", block)
	}
	for _, want := range f.Hits {
		if !slices.ContainsFunc(strings.Split(hits[1], ", "), func(s string) bool {
			v, err := strconv.ParseFloat(strings.TrimSuffix(s, " s"), 64)
			return err == nil && near(v, want, 0.05)
		}) {
			t.Errorf("hits %q lack one at %.1f s", hits[1], want)
		}
	}
	sil := regexp.MustCompile(`(?m)^- Silences[^:]*: (\d+\.\d+)–(\d+\.\d+) s`).FindStringSubmatch(block)
	if sil == nil {
		t.Fatalf("measured block lists no silence:\n%s", block)
	}
	if from, _ := strconv.ParseFloat(sil[1], 64); !near(from, 3.5, 0.05) {
		t.Errorf("silence from %s, want 3.5", sil[1])
	}
	for _, w := range []string{"LUFS", "Tempo"} {
		if !strings.Contains(block, w) {
			t.Errorf("measured block should give the %s:\n%s", w, block)
		}
	}
	// Each scene change on a hit, by its time, as the task file lists it: a
	// sentence naming one is judged against the block.
	if !regexp.MustCompile(`(?m)^- Scene changes on a hit: 1 of 1: 3\.000 s \(hit at \d\.\d{3} s\)$`).MatchString(block) {
		t.Errorf("measured block should list the scene change at 3.000 s on its hit:\n%s", block)
	}
	if len(full.Palette.Colours) == 0 {
		t.Fatal("no palette measured")
	}
	for _, c := range full.Palette.Colours {
		if !strings.Contains(block, c.Hex) {
			t.Errorf("measured block lacks the palette colour %s:\n%s", c.Hex, block)
		}
	}
}

// claims --changed lists only the claims new or changed since the last
// claims run, each numbered as in the full claims.md, under its heading with
// its stills.
func TestClaimsChangedListsOnlyTheClaimsNewOrChangedSinceTheLastRun(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue fills the frame."
	writeDraft(t, p, d)
	first, _ := claimsMD(t, e, film)
	if first.Changed != first.Count {
		t.Errorf("first run: changed %d, want every claim (%d)", first.Changed, first.Count)
	}
	e.MustRun("claims", film, "--sent") // the first list needs --sent too
	beatAt(d, 1)["shot"] = "The blue fills the frame. The blue holds."
	bd := d["breakdown"].(map[string]any)
	bd["borrow"] = append(bd["borrow"].([]any), map[string]any{"idea": "end on still bars", "at": []any{p.Frames[len(p.Frames)-1].Seconds}})
	writeDraft(t, p, d)
	out, md := claimsMD(t, e, film, "--changed")
	if out.Changed != 2 || out.ChangedClaims == "" {
		t.Fatalf("changed %d in %q, want the 2 new sentences listed", out.Changed, out.ChangedClaims)
	}
	b, err := os.ReadFile(out.ChangedClaims)
	if err != nil {
		t.Fatal(err)
	}
	// Which file goes to the checker is plain: the next steps name
	// claims-changed.md and not claims.md, and claims.md says up top that
	// it is the full list and the checker gets claims-changed.md.
	next := strings.Join(out.Next, "\n")
	if !strings.Contains(next, "claims-changed.md") || !strings.Contains(next, "not claims.md") {
		t.Errorf("next %q should say to give the checker claims-changed.md, not claims.md", out.Next)
	}
	if head, _, _ := strings.Cut(md, "## Claims"); !strings.Contains(head, "claims-changed.md") || !strings.Contains(head, "not this file") {
		t.Errorf("claims.md after --changed should say up top that the checker gets claims-changed.md, not this file:\n%s", head)
	}
	if plain, md := claimsMD(t, e, film); plain.Changed == 0 || strings.Contains(md, "not this file") {
		t.Errorf("a plain claims run writes the list to hand over: claims.md should carry no note pointing elsewhere")
	}
	changed, all := numbered(string(b)), numbered(md)
	if len(changed) != 2 {
		t.Fatalf("changed claims %v, want 2:\n%s", changed, b)
	}
	for line, n := range changed {
		if all[line] != n {
			t.Errorf("changed claim %q is numbered %s, but %s in claims.md", line, n, all[line])
		}
		if !strings.Contains(line, "The blue holds.") && !strings.Contains(line, "end on still bars") {
			t.Errorf("claim %q did not change", line)
		}
	}
	cl := claimLines(t, string(b))
	if _, stills := claimWith(t, cl, "The blue holds."); len(stills) == 0 {
		t.Errorf("a changed claim lists no stills:\n%s", b)
	}
	if !strings.Contains(string(b), "Measured, don't check") {
		t.Errorf("the changed claims should carry the measured block too:\n%s", b)
	}
	// Not yet marked as sent: a second run lists them again.
	again, _ := claimsMD(t, e, film, "--changed")
	if again.Changed != 2 {
		t.Errorf("run again before --sent: changed %d, want the same 2", again.Changed)
	}
	e.MustRun("claims", film, "--sent")
	after, _ := claimsMD(t, e, film, "--changed")
	if after.Changed != 0 {
		t.Errorf("nothing changed since the list was sent: changed %d, want 0", after.Changed)
	}
	// Nothing to check: the next steps send nothing to the checker.
	if next := strings.Join(after.Next, "\n"); strings.Contains(next, "Give the checker") || strings.Contains(next, "--sent") || !strings.Contains(next, "validate") {
		t.Errorf("no claim changed: next %q should say there is nothing to check and go on to validate", after.Next)
	}
}

// Text the uncertainty section names (small, blurred or cut off) is covered:
// claims.md and claims-changed.md list those entries, marked covered, and
// each unquoted ask leaves them out, so the checker stops listing them.
// Entries naming no text are not listed.
func TestClaimsListTheTextTheUncertaintySectionCovers(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	text := "The corner label 'v2.1 beta' on the blue is cut off by the frame's edge on the crop at 3.000 s, so it is not quoted."
	other := "The sound's tempo is a guess."
	d["breakdown"].(map[string]any)["uncertainty"] = []any{text, other}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	e.MustRun("claims", film, "--sent")
	beatAt(d, 1)["shot"] = "The blue holds."
	writeDraft(t, p, d)
	out, _ := claimsMD(t, e, film, "--changed")
	changed, err := os.ReadFile(out.ChangedClaims)
	if err != nil {
		t.Fatal(err)
	}
	for name, list := range map[string]string{"claims.md": md, "claims-changed.md": string(changed)} {
		head, rest, ok := strings.Cut(list, "## Covered by the uncertainty section")
		if !ok || !strings.Contains(rest, "- "+text) || strings.Contains(rest, other) {
			t.Errorf("%s should list the uncertainty entry naming text (only) under a Covered section:\n%s", name, list)
			continue
		}
		if !strings.Contains(head+rest, "nor any entry under Covered") {
			t.Errorf("%s: the unquoted ask should leave out the text the Covered entries name:\n%s", name, list)
		}
	}
}

// A claim the checker found not visible may be fixed only by citing more
// stills, which re-lists nothing: claims --changed --also <numbers> brings
// those claims back, numbered as in the list last handed over, without
// re-sending the rest; a number no claim of that list has is an error.
func TestClaimsChangedAlsoBringsBackNamedClaims(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	b1 := beatAt(d, 1)
	b1["shot"] = "The blue fills the frame. The blue holds."
	writeDraft(t, p, d)
	first, md := claimsMD(t, e, film)
	e.MustRun("claims", film, "--sent")
	n := numbered(md)[fmt.Sprintf("`shot`: The blue holds.")]
	if n == "" {
		t.Fatalf("no numbered claim 'The blue holds.' in:\n%s", md)
	}
	// Fixed by citing another still: nothing names it, so plain --changed
	// sends nothing.
	b1["at"] = append(b1["at"].([]any), fetched(t, e, film, 2)[1])
	writeDraft(t, p, d)
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed != 0 {
		t.Fatalf("a still added: changed %d, want 0", out.Changed)
	}
	out, _ := claimsMD(t, e, film, "--changed", "--also", n)
	b, err := os.ReadFile(out.ChangedClaims)
	if err != nil {
		t.Fatal(err)
	}
	changed := numbered(string(b))
	if out.Changed != 1 || len(changed) != 1 || changed["`shot`: The blue holds."] != n {
		t.Errorf("--also %s: changed %d, %v; want claim %s alone, numbered %s:\n%s", n, out.Changed, changed, n, n, b)
	}
	e.MustRun("claims", film, "--sent")
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed != 0 {
		t.Errorf("after --sent: changed %d, want 0", out.Changed)
	}
	for _, bad := range [][]string{
		{"claims", film, "--changed", "--also", strconv.Itoa(first.Count + 1)},
		{"claims", film, "--changed", "--also", "x"},
		{"claims", film, "--also", n},
	} {
		if r := e.Run(bad...); r.Code == 0 {
			t.Errorf("%v: exit 0, want an error", bad)
		}
	}
}

// claims --changed compares against the list last sent to the checker
// (the first claims run, then each list marked with claims --sent): a plain
// run in between keeps it, and so does a --changed run, so claims changed
// before a list was sent are listed again until it is. A claim is changed
// when its words changed or a still it was checked on changed: lost, or
// re-extracted into another picture. A still added to its field (a time
// added to its at, a new look crop) re-lists only the claims naming its
// time, and a beat retimed re-flags nothing. An act title's stills are
// listed in the changed file, where its beats may not be.
func TestClaimsChangedComparesAgainstTheListLastSentToTheChecker(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue fills the frame. The blue holds."
	writeDraft(t, p, d)
	first, _ := claimsMD(t, e, film) // sent whole to the checker
	e.MustRun("claims", film, "--sent")

	// Beat 1 retimed: nothing changed.
	b1 := beatAt(d, 1)
	b1["endSeconds"], beatAt(d, 2)["startSeconds"] = 3.96, 3.96
	d["acts"].([]any)[1].(map[string]any)["startSeconds"] = 2.0
	writeDraft(t, p, d)
	if out, _ := claimsMD(t, e, film); out.Changed != 0 {
		t.Errorf("a beat retimed: changed %d, want 0", out.Changed)
	}
	// A still added to beat 1 and a new look crop of a time it cites (as for
	// a quote added): no claim names them, so nothing comes back.
	cited := b1["at"].([]any)[0].(float64)
	extra := fetched(t, e, film, 2)[1]
	b1["at"] = append(b1["at"].([]any), extra)
	writeDraft(t, p, d)
	e.MustRun("look", film, fmt.Sprintf("%.3f", cited), "--crop", "0,0,50,50")
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed != 0 {
		b, _ := os.ReadFile(out.ChangedClaims)
		t.Errorf("a still added to beat 1 and a look crop of its time: changed %d, want 0:\n%s", out.Changed, b)
	}
	// The act holding beat 1 renamed: listed with its stills, not pointed above.
	d["acts"].([]any)[1].(map[string]any)["title"] = "The blue held"
	writeDraft(t, p, d)
	out, _ := claimsMD(t, e, film, "--changed")
	b, err := os.ReadFile(out.ChangedClaims)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	act := md[strings.Index(md, "### acts["):]
	if out.Changed != 1 || strings.Contains(act, "listed above") || !strings.Contains(act, filepath.Base(fmt.Sprintf("%08.3f.jpg", extra))) {
		t.Errorf("an act title renamed: changed %d, want it alone, listed with its own stills:\n%s", out.Changed, md)
	}
	// Reworded before that list was sent: a second --changed run keeps the
	// act and adds the reworded claim; a plain run counts them too.
	b1["shot"] = "The blue fills the frame. The blue holds still."
	writeDraft(t, p, d)
	if plain, _ := claimsMD(t, e, film); plain.Changed != out.Changed+1 {
		t.Errorf("a plain run: changed %d, want %d", plain.Changed, out.Changed+1)
	}
	second, _ := claimsMD(t, e, film, "--changed")
	b, _ = os.ReadFile(second.ChangedClaims)
	if changed := numbered(string(b)); !hasLine(changed, "The blue held") || !hasLine(changed, "The blue holds still.") || hasLine(changed, "The blue fills the frame.") {
		t.Errorf("second --changed before --sent: %v, want the act and the reworded claim", changed)
	}
	// Marked as sent: only what changes after. The count is the claims of
	// the list handed over (claims-changed.md), the draft's total labelled
	// as such.
	var sent struct {
		claimsSentOut
		Total int `json:"total"`
	}
	e.MustRun("claims", film, "--sent").Decode(t, &sent)
	marked := fmt.Sprintf("Marked the %d claims of claims-changed.md", second.Changed)
	if sent.Sent != second.Changed || sent.Total != second.Count || !strings.Contains(strings.Join(sent.Next, "\n"), marked) {
		t.Errorf("--sent %+v: want %q, sent %d, total %d", sent, marked, second.Changed, second.Count)
	}
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed != 0 {
		t.Errorf("after --sent: changed %d, want 0", out.Changed)
	}
	b1["at"] = []any{extra}
	writeDraft(t, p, d)
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed < 3 || out.Changed >= first.Count {
		t.Errorf("beat 1 lost stills: changed %d, want its claims (and its act's title) only", out.Changed)
	}
	// A still re-extracted into another picture under its name: the claims
	// checked on it come back.
	e.MustRun("claims", film, "--sent")
	still := filepath.Join(p.Folder, "frames", "scene-2", fmt.Sprintf("%08.3f.jpg", extra))
	other, err := os.ReadFile(p.Frames[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(still, other, 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := claimsMD(t, e, film, "--changed"); out.Changed < 3 || out.Changed >= first.Count {
		t.Errorf("beat 1's still re-extracted: changed %d, want its claims (and its act's title) only", out.Changed)
	}
}

// On a --changed round the checker sees only some claims of a beat: under
// each beat with a changed claim, claims-changed.md gives the beat's whole
// on-screen text as context, already quoted and not to check, and asks for
// unquoted text only against it.
func TestClaimsChangedGivesEachChangedBeatsWholeOnScreenText(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue fills the frame."
	beatAt(d, 1)["onScreenText"] = "BLUE; FIELD"
	writeDraft(t, p, d)
	claimsMD(t, e, film)
	e.MustRun("claims", film, "--sent")
	beatAt(d, 1)["shot"] = "The blue fills the whole frame."
	writeDraft(t, p, d)
	out, _ := claimsMD(t, e, film, "--changed")
	b, err := os.ReadFile(out.ChangedClaims)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	if changed := numbered(md); len(changed) != 1 || !hasLine(changed, "The blue fills the whole frame.") {
		t.Fatalf("changed claims %v, want only the reworded shot", changed)
	}
	at := strings.Index(md, "### breakdown.beats[1]")
	if at < 0 {
		t.Fatalf("no beats[1] heading:\n%s", md)
	}
	sec := md[at:]
	if end := strings.Index(sec[4:], "###"); end >= 0 {
		sec = sec[:end+4]
	}
	if end := strings.Index(sec, "## Measured"); end >= 0 {
		sec = sec[:end]
	}
	ctx := regexp.MustCompile(`(?m)^- Already quoted in this beat, don't check: (.*)$`).FindStringSubmatch(sec)
	if ctx == nil || !strings.Contains(ctx[1], `"BLUE"`) || !strings.Contains(ctx[1], `"FIELD"`) {
		t.Errorf("beats[1] should give its whole on-screen text as context, already quoted:\n%s", sec)
	}
	n := numbered(md)["`shot`: The blue fills the whole frame."]
	ask := regexp.MustCompile(`(?m)^   - \(also answer ` + "`" + n + `: unquoted: …` + "`" + `.*$`).FindString(sec)
	if ask == "" || !strings.Contains(ask, "already quoted") {
		t.Errorf("beats[1] should ask once for unquoted text against the text already quoted (answer line %s):\n%s", n, sec)
	}
	// A beat with no changed claim gets no context.
	if strings.Contains(md, "### breakdown.beats[0]") || strings.Count(md, "\n- Already quoted in this beat") != 1 {
		t.Errorf("only beats[1] changed:\n%s", md)
	}
}

type claimsSentOut struct {
	Sent int    `json:"sent"`
	List string `json:"list"`
	// ChangedSince are the claims (numbered as in claims.md) changed since
	// the list marked was written: the next --changed lists them.
	ChangedSince []string `json:"changedSince"`
	Next         []string `json:"next"`
}

// claims --sent marks exactly the list last written: every list, the first
// plain one included, needs it right after it is handed over. It says how
// many claims it marked, that later edits are not covered, and which claims
// changed since the list was written (the next --changed lists them).
func TestClaimsSentMarksExactlyTheListLastWritten(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue fills the frame. The blue holds."
	writeDraft(t, p, d)
	var first struct {
		claimsOut
		NeedsSent bool `json:"needsSent"`
	}
	e.MustRun("claims", film).Decode(t, &first)
	if next := strings.Join(first.Next, "\n"); !first.NeedsSent || !strings.Contains(next, "--sent") || !strings.Contains(next, "right after") {
		t.Errorf("first list: needsSent %v, next %q: want it to need --sent, right after handing it over", first.NeedsSent, first.Next)
	}
	// Not marked: the next --changed lists every claim again.
	if again, _ := claimsMD(t, e, film, "--changed"); again.Changed != first.Count {
		t.Errorf("first list never marked sent: --changed lists %d, want all %d", again.Changed, first.Count)
	}
	claimsMD(t, e, film)
	sent := testkit.JSON[claimsSentOut](e, "claims", film, "--sent")
	if sent.Sent != first.Count || len(sent.ChangedSince) != 0 || !strings.Contains(strings.Join(sent.Next, "\n"), "not covered") {
		t.Errorf("--sent %+v: want all %d marked, none changed since, and later edits said not to be covered", sent, first.Count)
	}

	// A list written, then the draft edited before --sent: the list as
	// written is marked, and the edit is named and listed next.
	beatAt(d, 1)["shot"] = "The blue fills the whole frame. The blue holds."
	writeDraft(t, p, d)
	claimsMD(t, e, film, "--changed") // handed over
	beatAt(d, 1)["shot"] = "The blue fills the whole frame. The blue holds still."
	writeDraft(t, p, d)
	sent = testkit.JSON[claimsSentOut](e, "claims", film, "--sent")
	if len(sent.ChangedSince) != 1 || !strings.Contains(sent.ChangedSince[0], "The blue holds still.") || !strings.Contains(strings.Join(sent.Next, "\n"), "--changed") {
		t.Errorf("--sent after an edit: %+v, want the edited claim named and claims --changed next", sent)
	}
	out, _ := claimsMD(t, e, film, "--changed")
	b, _ := os.ReadFile(out.ChangedClaims)
	if changed := numbered(string(b)); len(changed) != 1 || !hasLine(changed, "The blue holds still.") {
		t.Errorf("--changed after it: %v, want only the claim edited after the list was written", changed)
	}
	e.MustRun("claims", film, "--sent")

	// A still added for one claim (it names the time) re-lists only it, not
	// the rest of its beat.
	extra := fetched(t, e, film, 2)[1]
	beatAt(d, 1)["shot"] = fmt.Sprintf("The blue fills the whole frame. The blue holds still. It is plain at %.3f s.", extra)
	writeDraft(t, p, d)
	claimsMD(t, e, film, "--changed")
	e.MustRun("claims", film, "--sent")
	b1 := beatAt(d, 1)
	b1["at"] = append(b1["at"].([]any), extra)
	writeDraft(t, p, d)
	out, _ = claimsMD(t, e, film, "--changed")
	b, _ = os.ReadFile(out.ChangedClaims)
	changed := numbered(string(b))
	if !hasLine(changed, fmt.Sprintf("It is plain at %.3f s.", extra)) || hasLine(changed, "The blue holds still.") || hasLine(changed, "The blue fills") || hasLine(changed, `on screen: "BLUE"`) {
		t.Errorf("a still added for one claim: changed %v, want that claim, not the rest of the beat", changed)
	}
	e.MustRun("claims", film, "--sent")

	// Beats renumbered (beat 0 split in two): confirmed claims of the beats
	// after it are not listed again.
	bs := beats(d)
	b0 := bs[0].(map[string]any)
	split := map[string]any{"startSeconds": 1.0, "endSeconds": b0["endSeconds"], "purpose": b0["purpose"], "shot": "The pattern keeps moving.", "onScreenText": nil, "at": []any{1.0}}
	b0["endSeconds"] = 1.0
	d["breakdown"].(map[string]any)["beats"] = append([]any{b0, split}, bs[1:]...)
	writeDraft(t, p, d)
	out, _ = claimsMD(t, e, film, "--changed")
	b, _ = os.ReadFile(out.ChangedClaims)
	if changed := numbered(string(b)); hasLine(changed, "The blue holds still.") || !hasLine(changed, "The pattern keeps moving.") {
		t.Errorf("beats renumbered: changed %v, want the new beat's claims, not beat 1's (now beat 2)", changed)
	}
}

// Claims changed after the last list marked sent were never checked:
// validate warns, naming them and pointing to claims --changed, and report
// prints the same note. Never marking a list at all is the same.
func TestValidateAndReportNameClaimsChangedAfterTheLastSentList(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	beatAt(d, 1)["shot"] = "The blue fills the frame."
	ws := warningsAt(t, e, film, p, d, "claims")
	wantWarning(t, ws, "--sent")
	claimsMD(t, e, film)
	e.MustRun("claims", film, "--sent")
	if ws := warningsAt(t, e, film, p, d, "claims"); len(ws) != 0 {
		t.Errorf("every claim as sent: warnings %+v, want none", ws)
	}
	beatAt(d, 1)["shot"] = "The blue fills the whole frame."
	ws = warningsAt(t, e, film, p, d, "claims")
	wantWarning(t, ws, "1 claim", "The blue fills the whole frame.", "claims", "--changed")
	var rep struct {
		Report string `json:"report"`
		Note   string `json:"note"`
	}
	e.MustRun("report", film).Decode(t, &rep)
	if !strings.Contains(rep.Note, "The blue fills the whole frame.") || !strings.Contains(rep.Note, "--changed") {
		t.Errorf("report note %q, want the claim changed since the last sent list and claims --changed", rep.Note)
	}
}

// hasLine says whether a claim line (number dropped) holds text.
func hasLine(lines map[string]string, text string) bool {
	for l := range lines {
		if strings.Contains(l, text) {
			return true
		}
	}
	return false
}

// A still a beat cites from before its start, to date an onset ("between a
// and b s"), is marked so under the beat: the checker lists no text from it
// as unquoted in that beat. The brief says so, and asks for unquoted text
// only where claims.md asks for it (after a beat's last on-screen text),
// never after a type or colour claim.
func TestClaimsMarksAStillBeforeTheBeatAsForDating(t *testing.T) {
	e, film, p, d := preparedCuts(t) // scenes at 0, 2, 4 s; beat 1 shows BLUE
	var before, after string
	b := -1.0
	for _, fr := range p.Frames {
		if fr.Seconds < 2-0.0005 {
			b, before = fr.Seconds, fr.Path
		}
		if fr.Seconds == 2 {
			after = fr.Path
		}
	}
	if b < 0 || after == "" {
		t.Fatalf("frames %v: want one before 2.000 and one at it", p.Frames)
	}
	beatAt(d, 1)["shot"] = fmt.Sprintf("The blue comes in between %.3f and 2.000 s.", b)
	beatAt(d, 1)["at"] = []any{b, 2.0}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	// The beat's still list: from under its heading to its first claim.
	_, sec, _ := strings.Cut(md, "### breakdown.beats[1]")
	_, sec, _ = strings.Cut(sec, "\n\n")
	sec, _, _ = strings.Cut(sec, "\n\n")
	var mark, plain bool
	for _, l := range strings.Split(sec, "\n") {
		if strings.Contains(l, filepath.Base(before)) {
			mark = strings.Contains(l, "(before this beat, for dating)")
		}
		if strings.Contains(l, filepath.Base(after)) {
			plain = !strings.Contains(l, "before this beat")
		}
	}
	if !mark || !plain {
		t.Errorf("under beat 1, the still before 2.000 s should be marked before this beat, for dating, and the one at 2.000 s not:\n%s", sec)
	}
	task := readTask(t, p)
	for _, w := range []string{"before this beat, for dating", "and only there"} {
		if !strings.Contains(task, w) || !strings.Contains(md, w) {
			t.Errorf("the checker brief and claims.md should say %q", w)
		}
	}
}
