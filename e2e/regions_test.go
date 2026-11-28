package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// cameraKinds are the moves that say the whole frame moved.
var cameraKinds = []string{"pan-left", "pan-right", "tilt-up", "tilt-down", "push-in", "pull-out", "drift"}

// The camera table names a pan, tilt, push or pull only when the whole frame
// moves. Part of the frame moving while a large part holds still is a layer
// move, which says what holds and which way the rest goes, unless the rest
// scales: then it is a push or pull with its factor, saying what holds;
// graphics fading in on a plain ground move nothing, and are unclear.
func TestTheCameraMovesOnlyWhenTheWholeFrameMoves(t *testing.T) {
	for _, tc := range []struct {
		f      testkit.Film
		at     float64
		move   string
		saying []string
	}{
		// The wall slides left under a fixed band across the top.
		{testkit.FilmLayer, 2.5, "layer", []string{"top", "hold", "left"}},
		// A panel grows 1.67x on the right while the phone on the left
		// holds: a push-in on it.
		{testkit.FilmScale, 1.0, "push-in", []string{"left", "hold", "grows"}},
		// Graphics fade in on a plain blue ground.
		{testkit.FilmGraphics, 2.2, "unclear", nil},
		// A small picture zooms on itself in a plain ground that shows no
		// move.
		{testkit.FilmObject, 2.5, "", nil},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			s := scenesOf(t, testkit.New(t), tc.f.Path(t))
			sc := s.Scenes[0]
			got := moveAt(sc.Camera, tc.at)
			if tc.move != "" && got.Move != tc.move {
				t.Fatalf("at %.1f s the camera %+v, want %s (all %+v)", tc.at, got, tc.move, sc.Camera)
			}
			for _, w := range tc.saying {
				if !strings.Contains(got.Note, w) {
					t.Errorf("at %.1f s the note %q should say %q", tc.at, got.Note, w)
				}
			}
			if tc.move != "" && tc.move != "unclear" && got.Amount <= 0 {
				t.Errorf("a layer move goes some way: %+v", got)
			}
			for _, c := range sc.Camera {
				if slices.Contains(cameraKinds, c.Move) && c.Move != tc.move {
					t.Errorf("the whole frame never moves, but the camera lists %+v", c)
				}
			}
		})
	}
}

// rowsOver are the camera rows of cam overlapping [from, to].
func rowsOver(cam []cameraOut, from, to float64) []cameraOut {
	var out []cameraOut
	for _, c := range cam {
		if c.To > from && c.From < to {
			out = append(out, c)
		}
	}
	return out
}

// Something appearing or changing on a frame that otherwise holds (text
// typing on, a title fading in and growing) is no move and no hold: its
// rows are unclear.
func TestNewContentOnAStillFrameIsUnclear(t *testing.T) {
	for _, tc := range []struct {
		f        testkit.Film
		scene    int
		from, to float64 // where things appear
	}{
		// Typing beside a still picture.
		{testkit.FilmTypeOnPicture, 1, 1.2, 2.0},
		// Typing on a plain card.
		{testkit.FilmTyping, 2, 2.3, 3.4},
		// A small title fading in while it grows and moves.
		{testkit.FilmTitleGrow, 1, 0.5, 0.75},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			sc := scenesOf(t, testkit.New(t), tc.f.Path(t)).Scenes[tc.scene-1]
			for _, c := range rowsOver(sc.Camera, tc.from, tc.to) {
				if c.Move != "unclear" {
					t.Errorf("while things appear (%.1f-%.1f s) the camera lists %+v, want unclear (all %+v)", tc.from, tc.to, c, sc.Camera)
				}
			}
			for _, c := range sc.Camera {
				if slices.Contains(cameraKinds, c.Move) {
					t.Errorf("nothing moves the whole frame, but the camera lists %+v", c)
				}
			}
		})
	}
}

// Where a scene change measures a move (a push, a pull, a slide, part of
// the frame scaling, or the move a cut sits inside), the camera rows over
// it make that move, whatever the frame's own steps would say.
func TestTheCameraRowAgreesWithTheMeasuredTransition(t *testing.T) {
	for _, tc := range []struct {
		f     testkit.Film
		scene int
		at    float64
		move  string
	}{
		// A pull-back towards the top edge, which also slides the picture.
		{testkit.FilmPullTop, 1, 3.3, "pull-out"},
		// A pull-back with a cut inside it: both sides of the cut.
		{testkit.FilmCutInMove, 1, 3.0, "pull-out"},
		{testkit.FilmCutInMove, 2, 3.4, "pull-out"},
		// A slide left: the camera pans right.
		{testkit.FilmSlide, 1, 3.15, "pan-right"},
		// A swap by scale on the right while the left holds.
		{testkit.FilmScale, 1, 2.9, "layer"},
	} {
		t.Run(fmt.Sprintf("%s-%g", tc.f.Name, tc.at), func(t *testing.T) {
			t.Parallel()
			sc := scenesOf(t, testkit.New(t), tc.f.Path(t)).Scenes[tc.scene-1]
			got := moveAt(sc.Camera, tc.at)
			if got.Move != tc.move || !strings.Contains(got.Note, "scene table") {
				t.Fatalf("at %.2f s the camera %+v, want %s naming the scene table's move (all %+v)", tc.at, got, tc.move, sc.Camera)
			}
			if got.Move != "layer" && got.Amount <= 0 {
				t.Errorf("a move goes some way: %+v", got)
			}
		})
	}
}

// When a panel grows while the phone beside it shrinks, the layer row names
// both parts; when only one part scales, the row doesn't say the rest holds.
func TestALayerRowNamesBothPartsThatScale(t *testing.T) {
	for _, tc := range []struct {
		f    testkit.Film
		at   float64
		want []string
	}{
		{testkit.FilmScaleBoth, 2.7, []string{"the right half grows", "the left half shrinks"}},
		{testkit.FilmScale, 2.9, []string{"the rest is not measured to hold"}},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			sc := scenesOf(t, testkit.New(t), tc.f.Path(t)).Scenes[0]
			got := moveAt(sc.Camera, tc.at)
			for _, w := range tc.want {
				if got.Move != "layer" || !strings.Contains(got.Note, w) {
					t.Errorf("at %.2f s the camera %+v, want a layer row saying %q", tc.at, got, w)
				}
			}
		})
	}
}

// Part of the frame settling under a band that holds still is no pan or
// tilt, however little the rest moves.
func TestNoPanOrTiltWhileALargeRegionHolds(t *testing.T) {
	t.Parallel()
	f := testkit.FilmSettle
	sc := scenesOf(t, testkit.New(t), f.Path(t)).Scenes[0]
	for _, c := range sc.Camera {
		if slices.Contains(cameraKinds, c.Move) {
			t.Errorf("the top band holds still, but the camera lists %+v (all %+v)", c, sc.Camera)
		}
	}
	if got := moveAt(sc.Camera, 1.3); got.Move != "layer" || !strings.Contains(got.Note, f.LayerHolds) {
		t.Errorf("at 1.3 s the camera %+v, want a layer move with the %s holding", got, f.LayerHolds)
	}
}

// The task file explains the layer move and lists it with its note.
func TestTheTaskFilesCameraTableListsLayerMovesWithTheirNote(t *testing.T) {
	t.Parallel()
	e := testkit.New(t)
	p := prepare(t, e, testkit.FilmLayer.Path(t))
	task := readTask(t, p)
	if !strings.Contains(task, "| scene | from | to | camera | amount | note |") || !strings.Contains(task, "layer") {
		t.Fatalf("task file's camera table lacks layer moves and notes:\n%s", task)
	}
	for _, c := range p.Scenes[0].Camera {
		if row := fmt.Sprintf("| 1 | %.3f | %.3f | %s | %.1f ", c.From, c.To, c.Move, c.Amount); !strings.Contains(task, row) || !strings.Contains(task, c.Note+" |") {
			t.Errorf("task file lacks the camera row %q", row)
		}
	}
}

// A transition's still is the frame its evidence names: the held plain
// ground of a dissolve, the peak blur of a whip, the blend of a crossfade;
// and the task file's mid-change still is the sampled frame there.
func TestTheMidChangeStillSitsOnTheEvidence(t *testing.T) {
	for _, tc := range []struct {
		f      testkit.Film
		lo, hi float64 // where the evidence shows
	}{
		// Plain ground 2.4-2.8 s.
		{testkit.FilmDip, 2.4, 2.8},
		// Blurred 3.01-3.27 s.
		{testkit.FilmWhip, 3.04, 3.24},
		// A blend all through 2.5-3.5 s, most even at 3.0 s.
		{testkit.FilmFade, 2.8, 3.2},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), tc.f.Path(t))
			tr := p.Scenes[1].Transition
			if tr == nil || tr.Still < tc.lo || tr.Still > tc.hi {
				t.Fatalf("transition %+v, want its still within %.2f-%.2f s", tr, tc.lo, tc.hi)
			}
			if !slices.ContainsFunc(p.Frames, func(fr sampledFrame) bool { return near(fr.Seconds, tr.Still, tc.f.Frame()) }) {
				t.Errorf("no frame sampled at the evidence still %.3f s: %v", tr.Still, p.Frames)
			}
			task := readTask(t, p)
			mid := ""
			for _, line := range strings.Split(task, "\n") {
				// The scene table's row: nine columns.
				if cols := strings.Split(line, "|"); strings.HasPrefix(line, "| 2 | ") && len(cols) == 11 {
					mid = strings.TrimSpace(cols[7])
				}
			}
			var at float64
			if _, err := fmt.Sscanf(mid, "%g", &at); err != nil || at < tc.lo || at > tc.hi {
				t.Errorf("task file's mid-change still %q, want one within %.2f-%.2f s", mid, tc.lo, tc.hi)
			}
		})
	}
}

type titleCardOut struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	TypesOn bool    `json:"typesOn"`
}

// Title cards (text on a plain ground, held) are found and listed in
// prepare's output and the task file.
func TestTitleCardsAreFoundAndListed(t *testing.T) {
	t.Parallel()
	f := testkit.FilmTitleCards
	e := testkit.New(t)
	p := testkit.JSON[struct {
		TitleCards []titleCardOut `json:"titleCards"`
		Task       string         `json:"task"`
	}](e, "breakdown", f.Path(t), "--full")
	if len(p.TitleCards) != len(f.TitleCards) {
		t.Fatalf("title cards %+v, want them at %v", p.TitleCards, f.TitleCards)
	}
	for i, c := range p.TitleCards {
		if !near(c.Start, f.TitleCards[i], f.Frame()) || c.End-c.Start < 1.5 || !c.TypesOn {
			t.Errorf("title card %d %+v, want one typing on from %.2f s, held about 2 s", i, c, f.TitleCards[i])
		}
	}
	compact := testkit.JSON[struct {
		TitleCards []titleCardOut `json:"titleCards"`
	}](e, "breakdown", f.Path(t))
	if !slices.Equal(compact.TitleCards, p.TitleCards) {
		t.Errorf("compact output title cards %+v, want %+v", compact.TitleCards, p.TitleCards)
	}
	task := readTask(t, prepareOut{Task: p.Task})
	if !strings.Contains(task, "## Title cards") {
		t.Fatalf("task file lacks the title cards:\n%s", task)
	}
	for _, c := range p.TitleCards {
		if row := fmt.Sprintf("| %.3f | %.3f | yes |", c.Start, c.End); !strings.Contains(task, row) {
			t.Errorf("task file lacks the title card row %q", row)
		}
	}
}

// Films with no text on a plain ground have no title cards.
func TestFilmsWithoutTextOnAPlainGroundHaveNoTitleCards(t *testing.T) {
	for _, f := range []testkit.Film{testkit.FilmCuts, testkit.FilmPan, testkit.FilmPulse, testkit.FilmGraphics} {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			p := testkit.JSON[struct {
				TitleCards []titleCardOut `json:"titleCards"`
			}](testkit.New(t), "breakdown", f.Path(t))
			if p.TitleCards == nil || len(p.TitleCards) != 0 {
				t.Errorf("title cards %+v, want an empty list", p.TitleCards)
			}
		})
	}
}

// With two or more title cards, an act must start at each one.
func TestActsMustStartAtEachTitleCard(t *testing.T) {
	t.Parallel()
	f := testkit.FilmTitleCards
	e := testkit.New(t)
	film := f.Path(t)
	p := prepare(t, e, film)
	d := oneBeatDraft(p)
	dur := p.Video.DurationSeconds
	// Acts at 0 and 8 s: none starts at the card at 4 s.
	d["acts"] = []any{
		map[string]any{"title": "One", "startSeconds": 0, "endSeconds": 8.0},
		map[string]any{"title": "Two", "startSeconds": 8.0, "endSeconds": dur},
	}
	writeDraft(t, p, d)
	ps := invalid(t, e, film)
	wantProblem(t, ps, "acts", "title card at 4.000")
	if hasProblem(ps, "acts", "title card at 8.000") || hasProblem(ps, "acts", "title card at 0.000") {
		t.Errorf("the cards at 0 and 8 s have their acts: %+v", ps)
	}
	// An act at every card passes.
	d["acts"] = []any{
		map[string]any{"title": "One", "startSeconds": 0, "endSeconds": 4.0},
		map[string]any{"title": "Two", "startSeconds": 4.0, "endSeconds": 8.0},
		map[string]any{"title": "Three", "startSeconds": 8.0, "endSeconds": dur},
	}
	writeDraft(t, p, d)
	e.MustRun("validate", film)
}

// With a single title card there is no rule: one act over the whole film
// passes.
func TestOneTitleCardSetsNoRuleForActs(t *testing.T) {
	t.Parallel()
	e := testkit.New(t)
	film := testkit.FilmTyping.Path(t)
	p := prepare(t, e, film)
	writeDraft(t, p, oneBeatDraft(p))
	e.MustRun("validate", film)
}
