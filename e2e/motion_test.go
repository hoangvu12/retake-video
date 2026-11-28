package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// A layer row needs a part that truly holds, within half a percent of the
// frame, while the rest truly moves: a caption drifting over a tilting
// picture holds nothing, so the camera tilts. A part that scales is fitted
// with its scale: a phone growing 2x beside a still band is a push-in with
// its factor, not a layer moving one way.
func TestALayerRowNeedsAPartThatTrulyHolds(t *testing.T) {
	t.Run("drifting caption over a tilt", func(t *testing.T) {
		t.Parallel()
		f := testkit.FilmOverlayTilt // tilts down 1.5-3.0 s, the caption drifting 5 px
		s := scenesOf(t, testkit.New(t), f.Path(t))
		cam := s.Scenes[0].Camera
		for _, c := range rowsOver(cam, 1.6, 2.9) {
			if c.Move == "layer" {
				t.Errorf("the caption drifts, so nothing holds: %+v (all %+v)", c, cam)
			}
		}
		if got := moveAt(cam, 2.25); got.Move != "tilt-down" {
			t.Errorf("at 2.25 s the camera %+v, want tilt-down (all %+v)", got, cam)
		}
	})
	t.Run("a part growing 2x", func(t *testing.T) {
		t.Parallel()
		f := testkit.FilmLayerGrow // the phone grows 60 to 110 px over 1.0-1.9 s
		s := scenesOf(t, testkit.New(t), f.Path(t))
		cam := s.Scenes[0].Camera
		got := moveAt(cam, 1.45)
		if got.Move != "push-in" || got.Amount < 60 || got.Amount > 140 || !strings.Contains(got.Note, "grows") || !strings.Contains(got.Note, "hold") {
			t.Fatalf("at 1.45 s the camera %+v, want a push-in of about 80%% that says what holds and that the rest grows (all %+v)", got, cam)
		}
		for _, c := range cam {
			if c.Move == "layer" && c.To > 1.0 && c.From < 1.9 && strings.Contains(c.Note, "moves") {
				t.Errorf("the phone grows, it moves no one way: %+v", c)
			}
		}
	})
	t.Run("a part rising at the same width", func(t *testing.T) {
		t.Parallel()
		f := testkit.FilmLayerRise // the phone rises 10 % of the height over 1.0-1.8 s, a sheet slides down
		s := scenesOf(t, testkit.New(t), f.Path(t))
		cam := s.Scenes[0].Camera
		got := moveAt(cam, 1.4)
		if got.Move != "layer" || !strings.Contains(got.Note, "moves up") || strings.Contains(got.Note, "grows") || got.Amount < 8 || got.Amount > 12 {
			t.Fatalf("at 1.4 s the camera %+v, want a layer that moves up about 10%% of the frame, nothing growing (all %+v)", got, cam)
		}
	})
}

// A layer row's amount names the axis it is measured on: a part moving up or
// down in % of the frame's height, one moving left or right in % of its
// width, in the task file's camera table.
func TestALayerRowsAmountNamesItsAxis(t *testing.T) {
	cases := []struct {
		f        testkit.Film
		at       float64
		way      string
		axis     string
		min, max float64
	}{
		{testkit.FilmLayerUp, 2.25, "moves up", "of the height", 26, 40}, // 60 px of 180
		{testkit.FilmLayerRise, 1.4, "moves up", "of the height", 8, 12}, // 18 px of 180
		{testkit.FilmLayer, 2.5, "left", "of the width", 25, 50},         // 130 px of 320
	}
	for _, tc := range cases {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			p := prepare(t, testkit.New(t), tc.f.Path(t))
			got := moveAt(p.Scenes[0].Camera, tc.at)
			if got.Move != "layer" || !strings.Contains(got.Note, tc.way) || got.Amount < tc.min || got.Amount > tc.max {
				t.Fatalf("at %.2f s the camera %+v, want a layer that %s %.0f-%.0f %% %s (all %+v)", tc.at, got, tc.way, tc.min, tc.max, tc.axis, p.Scenes[0].Camera)
			}
			row := fmt.Sprintf("| layer | %.1f %% %s | %s |", got.Amount, tc.axis, got.Note)
			if task := readTask(t, p); !strings.Contains(task, row) {
				t.Errorf("task file lacks the row ending %q", row)
			}
		})
	}
}

// No camera move is read through a dissolve: the rows over it are unclear,
// and the pan before it stops where the picture starts to fade.
func TestACameraSpanOverlappingADissolveIsUnclear(t *testing.T) {
	t.Parallel()
	f := testkit.FilmPanDissolve // pans from 0.5 s, dissolving 2.6-3.6 s
	s := scenesOf(t, testkit.New(t), f.Path(t))
	if len(s.Scenes) != 2 || s.Scenes[1].Transition == nil || s.Scenes[1].Transition.Kind != "dissolve" {
		t.Fatalf("scenes %+v, want two, the second coming in by a dissolve", s.Scenes)
	}
	tr := s.Scenes[1].Transition
	cam := s.Scenes[0].Camera
	if got := moveAt(cam, 1.5); got.Move != "pan-right" {
		t.Errorf("at 1.5 s the camera %+v, want pan-right (all %+v)", got, cam)
	}
	for _, c := range rowsOver(cam, tr.From+f.Frame(), s.Scenes[0].End) {
		if c.Move != "unclear" {
			t.Errorf("row %+v overlaps the dissolve from %.3f s: want unclear (all %+v)", c, tr.From, cam)
		}
	}
	if last := cam[len(cam)-1]; !strings.Contains(last.Note, "dissolve") {
		t.Errorf("the last row %+v should say it is the dissolve", last)
	}
}

// The end-card candidate starts where the picture stops changing: a logo
// growing in before it holds is noted as the scale-in, and the task file
// says how to fetch the start's still when no sampled frame shows it.
func TestTheEndCardStartsWhereThePictureStopsChanging(t *testing.T) {
	t.Parallel()
	f := testkit.FilmLogoIn // the logo grows 1.6x over 3.0-4.0 s, then holds to 6 s
	e := testkit.New(t)
	p := prepare(t, e, f.Path(t))
	k := p.EndCard
	if k == nil || !near(k.From, 4, 3*f.Frame()) || !near(k.To, 6, f.Frame()) {
		t.Fatalf("candidate %+v, want it held from about 4 to 6 s", k)
	}
	if k.ScaleIn == nil || !near(k.ScaleIn.From, 3, 2*f.Frame()) || !near(k.ScaleIn.To, k.From, 0.0005) || k.ScaleIn.Scale < 1.4 || k.ScaleIn.Scale > 1.9 {
		t.Fatalf("scale-in %+v, want about 1.6x from 3.0 s to where it holds", k.ScaleIn)
	}
	task := readTask(t, p)
	if !strings.Contains(task, fmt.Sprintf("grows %.2fx from %.3f to %.3f s", k.ScaleIn.Scale, k.ScaleIn.From, k.ScaleIn.To)) {
		t.Errorf("the End card section should note the scale-in:\n%s", task)
	}
	fetch := fmt.Sprintf("--from %.3f --to", k.From)
	if !k.StartSampled && !strings.Contains(task, fetch) {
		t.Errorf("no sampled frame shows the start, so the task file should fetch it (%q):\n%s", fetch, task)
	}
	// A card held from its cut has no scale-in.
	pe := prepare(t, e, testkit.FilmEndCard.Path(t))
	if pe.EndCard == nil || pe.EndCard.ScaleIn != nil {
		t.Errorf("end-card film: candidate %+v, want one with no scale-in", pe.EndCard)
	}
}

// Text typing on into a dissolve: its rows are unclear while it types, the
// dissolve's evidence still is its plainest frame (the held ground, not the
// washed-out veil before it), and the dense and every-frame runs before the
// change run on through the dissolve to that still.
func TestTextTypingIntoADissolveThroughAPlainGround(t *testing.T) {
	t.Parallel()
	f := testkit.FilmTypingDip // types from 0.3 s into a fade to the ground at 3.0-3.5 s, held to 3.6 s
	e := testkit.New(t)
	film := f.Path(t)
	p := prepare(t, e, film)
	if len(p.Scenes) != 2 || p.Scenes[1].Transition == nil || p.Scenes[1].Transition.Kind != "dissolve" {
		t.Fatalf("scenes %+v, want two, the second coming in by a dissolve", p.Scenes)
	}
	tr := p.Scenes[1].Transition
	if tr.Still < 3.5-f.Frame() || tr.Still > 3.6 || !strings.Contains(tr.Evidence, fmt.Sprintf("%.3f", tr.Still)) {
		t.Errorf("dissolve %+v: want its evidence still on the plain ground, 3.5-3.6 s", tr)
	}
	for _, c := range rowsOver(p.Scenes[0].Camera, 1.0, 3.5) {
		if c.Move != "unclear" {
			t.Errorf("row %+v: the line types on, so no hold or move (all %+v)", c, p.Scenes[0].Camera)
		}
	}
	var dense, every []frameRun
	for _, r := range frameRuns(t, p, film, 1) {
		switch {
		case r.step > 1.5*f.Frame():
			dense = append(dense, r)
		case r.step > 0:
			every = append(every, r)
		}
	}
	if len(dense) != 1 || !near(dense[0].to, tr.Still, 0.0005) {
		t.Errorf("dense runs %+v, want one up to the evidence still at %.3f s:\n%s", dense, tr.Still, strings.Join(p.Next, "\n"))
	}
	if len(every) != 1 || !near(every[0].to, tr.Still, 0.0005) || !near(every[0].from, tr.From-0.5, 0.0005) {
		t.Errorf("every-frame runs %+v, want one from 0.5 s before the dissolve to its evidence still at %.3f s", every, tr.Still)
	}
}
