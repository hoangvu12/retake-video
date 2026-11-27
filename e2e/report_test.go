package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type reportOut struct {
	Report string `json:"report"`
}

// checked prepares film, writes draft(p) and validates it.
func checked(t *testing.T, e *testkit.Env, film string, draft func(prepareOut) map[string]any) prepareOut {
	t.Helper()
	p := prepare(t, e, film)
	writeDraft(t, p, draft(p))
	if v := testkit.JSON[validateOut](e, "validate", film); !v.Valid {
		t.Fatalf("validate %+v", v)
	}
	return p
}

// report runs report on film and returns the path it printed and the
// Markdown it wrote.
func report(t *testing.T, e *testkit.Env, film string) (string, string) {
	t.Helper()
	out := testkit.JSON[reportOut](e, "report", film)
	b, err := os.ReadFile(out.Report)
	if err != nil {
		t.Fatalf("report printed %q: %v", out.Report, err)
	}
	return out.Report, string(b)
}

var mdImage = regexp.MustCompile(`!\[[^\]]*\]\(<?([^)>\s]+)>?(?: "[^"]*")?\)`)

func TestReportWritesMarkdownWithEveryCitedFrameAsARelativeImage(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := checked(t, e, film, func(p prepareOut) map[string]any { return cutsDraft(t, p) })
	c := testkit.JSON[checkedOut](e, "breakdown", film)

	path, md := report(t, e, film)
	if path != filepath.Join(p.Folder, "report.md") {
		t.Errorf("report at %s, want report.md in the film folder %s", path, p.Folder)
	}
	if strings.Contains(md, p.Folder) || strings.Contains(md, filepath.ToSlash(p.Folder)) {
		t.Errorf("the report names the film folder by its absolute path; images must be relative so the folder can move")
	}

	// Every image resolves relative to the report, and every cited frame is
	// one of them.
	images := map[string]bool{}
	for _, m := range mdImage.FindAllStringSubmatch(md, -1) {
		if filepath.IsAbs(m[1]) {
			t.Errorf("image %s is an absolute path", m[1])
		}
		abs := filepath.Join(filepath.Dir(path), filepath.FromSlash(m[1]))
		if _, err := os.Stat(abs); err != nil {
			t.Errorf("image %s does not resolve from the report: %v", m[1], err)
		}
		images[abs] = true
	}
	if len(c.FrameImages) == 0 {
		t.Fatal("no frame images in the checked breakdown")
	}
	for _, fi := range c.FrameImages {
		if !images[fi.URL] {
			t.Errorf("cited frame %.3f s (%s) is not an image in the report", fi.Seconds, fi.URL)
		}
	}

	for _, want := range []string{
		"# cuts", c.Breakdown.Summary, "feature-tour", "three held pictures", "a moving test pattern",
		"BLUE", "Pattern", "Colour", "cap height 12 %", "saturated test colours", "the film ends on bars",
		"hold each picture for 2 s", "2.00–4.00 s", "claim", "Speech not yet transcribed",
		"No stretch longer than 2 s went unseen", "claude-opus-5-5", "video-direction-v1-r2",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q:\n%s", want, md)
		}
	}
}

func TestReportWithoutACheckedBreakdownSaysToRunBreakdownAndValidate(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	wantRefusal := func(when string, words ...string) {
		t.Helper()
		r := e.Run("report", film)
		var out struct{ Error string }
		r.Decode(t, &out)
		if r.Code != 1 {
			t.Errorf("%s: exit %d, want 1", when, r.Code)
		}
		for _, w := range words {
			if !strings.Contains(out.Error, w) {
				t.Errorf("%s: error %q lacks %q", when, out.Error, w)
			}
		}
	}
	wantRefusal("before breakdown", "retake-video breakdown", "retake-video validate")
	p := prepare(t, e, film)
	wantRefusal("before validate", "retake-video breakdown", "retake-video validate")

	writeDraft(t, p, cutsDraft(t, p))
	testkit.JSON[validateOut](e, "validate", film)
	report(t, e, film)

	// A draft changed after the pass makes the checked breakdown stale.
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(p.Draft, later, later); err != nil {
		t.Fatal(err)
	}
	wantRefusal("after the draft changed", "no longer stands", "retake-video validate")
}

func TestAPostsDesignFilmsReportCreditsBrandAuthorAndOriginalPost(t *testing.T) {
	site := testkit.NewFakePostsDesign(t)
	e := testkit.New(t)
	site.Use(e)
	slug := "reflect-create-is-live-2026-10-22"
	checked(t, e, slug, func(p prepareOut) map[string]any { return cutsDraft(t, p) })

	_, md := report(t, e, slug)
	for _, want := range []string{
		"Create is live", "Reflect", "@reflectmoney", "https://x.com/reflectmoney",
		"https://x.com/reflectmoney/status/2113332492505927746", site.URL + "/" + slug,
	} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q:\n%s", want, md)
		}
	}
}

func TestReportPutsTheSoundInPlainWords(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmSound.Path(t)
	checked(t, e, film, oneBeatDraft)
	_, md := report(t, e, film)
	for _, want := range []string{"## Sound", "a hit lands on the cut to scene 2 at 3.00 s", "LUFS", "silent from 3."} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q:\n%s", want, md)
		}
	}
}

func TestReportSaysPlainlyWhenThereIsNoAudio(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmNoAudio.Path(t)
	checked(t, e, film, oneBeatDraft)
	_, md := report(t, e, film)
	if !strings.Contains(md, "The film has no audio") || strings.Contains(md, "LUFS") {
		t.Errorf("the report should say plainly the film has no audio:\n%s", md)
	}
}

func TestReportListsTheUnseenStretches(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmStatic.Path(t)
	p := checked(t, e, film, oneBeatDraft)
	if len(p.Unseen) == 0 {
		t.Fatalf("FilmStatic should leave a stretch unseen: %+v", p.Frames)
	}
	_, md := report(t, e, film)
	u := p.Unseen[0]
	if want := fmt.Sprintf("%s–%s s", twoDp(u.From), twoDp(u.To)); !strings.Contains(md, want) {
		t.Errorf("the report lacks the unseen stretch %q:\n%s", want, md)
	}
}

// twoDp writes seconds the way the report does: 2 decimals, or 3 when the
// third is not 0.
func twoDp(x float64) string {
	s := fmt.Sprintf("%.3f", x)
	return strings.TrimSuffix(s, "0")
}
