package e2e

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// On a plain ground the end card's scale-in is measured on what stands out
// from the ground, not the whole frame: a mark turning as it grows 1.75x
// is given about that, with its box at both ends in % of the frame, and
// the task file quotes them.
func TestAnEndCardScaleInOnAPlainGroundIsTheMarksOwnGrowth(t *testing.T) {
	t.Parallel()
	f := testkit.FilmLogoSpin // the mark grows 16 to 28 px high (8.9 to 15.6 %) over 2.0-2.6 s, then holds to 5 s
	e := testkit.New(t)
	p := prepare(t, e, f.Path(t))
	k := p.EndCard
	if k == nil || !near(k.To, 5, f.Frame()) || k.From < 2.4 || k.From > 2.8 {
		t.Fatalf("candidate %+v, want it held from about 2.6 to 5 s", k)
	}
	c := k.ScaleIn
	if c == nil || !near(c.From, 2, 2*f.Frame()) || c.By != "content" || c.Scale < 1.6 || c.Scale > 1.9 {
		t.Fatalf("scale-in %+v, want the mark's own growth, about 1.75x from 2.0 s", c)
	}
	if c.FromBox == nil || c.ToBox == nil || !near(c.FromBox.H, 8.9, 1.5) || !near(c.ToBox.H, 15.6, 1.5) || !near(c.ToBox.W, 8.75, 1.5) {
		t.Fatalf("boxes %+v to %+v, want about 8.9 %% then 15.6 %% of the frame's height (8.75 %% of its width)", c.FromBox, c.ToBox)
	}
	task := readTask(t, p)
	for _, want := range []string{
		fmt.Sprintf("grows %.2fx from %.3f to %.3f s", c.Scale, c.From, c.To),
		fmt.Sprintf("%.1f × %.1f %% of the frame's width × height at %.3f s", c.FromBox.W, c.FromBox.H, c.From),
		fmt.Sprintf("%.1f × %.1f %% at %.3f s", c.ToBox.W, c.ToBox.H, c.To),
	} {
		if !strings.Contains(task, want) {
			t.Errorf("the End card section should say %q:\n%s", want, task)
		}
	}
}

// A slide's move that runs on past the scene table's span continues as a
// row of the same move, saying so, instead of a layer row.
func TestASlideThatKeepsGoingIsOneMove(t *testing.T) {
	t.Parallel()
	f := testkit.FilmSlideOn // slides up over 3.0-3.3 s, rising 40 px more, slowing, to 3.9 s
	s := scenesOf(t, testkit.New(t), f.Path(t))
	if len(s.Scenes) != 2 || s.Scenes[1].Transition == nil || s.Scenes[1].Transition.Kind != "slide" {
		t.Fatalf("scenes %+v, want two, the second coming in by a slide", s.Scenes)
	}
	sc := s.Scenes[1]
	first := sc.Camera[0]
	if first.Move != "tilt-down" || !strings.Contains(first.Note, "keeps going") || first.To < 3.6 || first.To > 4.1 || first.Amount < 5 {
		t.Fatalf("the scene's first row %+v, want the slide's tilt-down keeping going to about 3.9 s (all %+v)", first, sc.Camera)
	}
	for _, c := range rowsOver(sc.Camera, sc.Start, 3.85) {
		if c.Move == "layer" {
			t.Errorf("the picture is still rising: %+v", c)
		}
	}
}

// A push gives one factor, the chain of the frame's fits from frame to
// frame; a subject growing faster than the frame is noted with its own.
// The task file's camera table and claims.md's measured block print it as
// a factor.
func TestAPushGivesTheFramesFactorAndItsFastestPart(t *testing.T) {
	t.Parallel()
	f := testkit.FilmPushSubject // the frame grows 1.5x over 0.5-3.0 s, the card at its centre 3x
	e := testkit.New(t)
	film := f.Path(t)
	p := prepare(t, e, film)
	if len(p.Scenes) != 1 {
		t.Fatalf("scenes %+v, want one", p.Scenes)
	}
	cam := p.Scenes[0].Camera
	got := moveAt(cam, 1.75)
	if got.Move != "push-in" || got.Factor < 1.2 || got.Factor > 1.7 || !near(got.Amount, (got.Factor-1)*100, 1) {
		t.Fatalf("at 1.75 s the camera %+v, want a push-in with one factor, about 1.4x over its span (all %+v)", got, cam)
	}
	if !strings.Contains(got.Note, fmt.Sprintf("grows %.2f×", got.Factor)) || !strings.Contains(got.Note, "fastest-growing part grows") {
		t.Errorf("the note %q should give the frame's factor and its fastest-growing part's", got.Note)
	}
	row := fmt.Sprintf("| 1 | %.3f | %.3f | push-in | %.2f× |", got.From, got.To, got.Factor)
	if task := readTask(t, p); !strings.Contains(task, row) {
		t.Errorf("the task file's camera table lacks %q:\n%s", row, task)
	}
	writeDraft(t, p, sceneDraft(t, p, nil))
	out := testkit.JSON[claimsOut](e, "claims", film)
	b, err := os.ReadFile(out.Claims)
	if err != nil {
		t.Fatal(err)
	}
	if md := string(b); !strings.Contains(md, row) {
		t.Errorf("claims.md's measured block lacks %q:\n%s", row, md)
	}
}
