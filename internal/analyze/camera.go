package analyze

import (
	"math"
	"slices"
)

// Camera motion per scene (ours): the camera's frame-to-frame steps (see
// Step) as stretches of one move each.
//
// Each step's move is read as rates in % of the frame per second, averaged
// over cameraSmooth seconds either side within the scene: pan (the picture
// moving sideways, in % of the frame's width), tilt (up or down, in % of
// its height) and zoom (its scale, halved: a 20% zoom moves the frame's
// edges by 10% of it, as a 10% pan does). The camera holds while every rate
// is under holdRate; otherwise it makes the move whose rate is largest, or
// drifts when the next largest comes within driftShare of it. Stretches of
// one move join, and a stretch shorter than cameraMinRun seconds joins the
// longer of its neighbours.
//
// The fit is of the whole frame: a move of part of it (a phone sliding over
// a still backdrop) shows smaller than it is, and local motion may read as
// a slow drift.
//
// Steps the move does not explain are left out (see cameraExplains), as are
// those in a dissolve, crossfade or change that ends the scene: a
// stretch of the scene with none is part of its neighbours' stretches, and
// a scene with none is one stretch, unclear.
//
// Measured on Timeless, one drift over a wall of type specimens: its pan
// runs at 4-25% of the width a second; it holds still from 8.9 to 11.7 s
// (under 2% a second; still between 9.0 and 11.6 s).
const (
	cameraSmooth = 0.2 // seconds either side
	holdRate     = 3.0 // % of the frame per second
	driftShare   = 0.7
	cameraMinRun = 0.3 // seconds
	// A step is read as a camera move when the picture changes under
	// cameraStill with no move (0..255, as Step's D), or the move explains
	// cameraExplains of the change; other steps (a fade, a window swapping)
	// are left out, and frames with none join their neighbours.
	cameraStill    = 1.0
	cameraExplains = 0.3
)

// Camera moves, as a CameraMove's Move.
const (
	MoveHold     = "hold"
	MovePanLeft  = "pan-left"
	MovePanRight = "pan-right"
	MoveTiltUp   = "tilt-up"
	MoveTiltDown = "tilt-down"
	MovePushIn   = "push-in"
	MovePullOut  = "pull-out"
	MoveDrift    = "drift"
	// MoveUnclear: no camera move could be read over the whole scene (the
	// picture changes in ways no move explains, such as a fade).
	MoveUnclear = "unclear"
)

// CameraMove is one stretch of a scene with one camera move, From to To
// seconds. Amount is how far it went: for a pan or tilt the picture's shift
// in % of the frame's width or height, for a push-in or pull-out its change
// of scale in % (25 is 1.25x), for a drift its shift in % of the frame's
// width, for a hold 0.
type CameraMove struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Move   string  `json:"move"`
	Amount float64 `json:"amount"`
}

// Camera lists the camera's moves over scenes[i], end to end.
func (m *Measure) Camera(scenes []Scene, i int) []CameraMove {
	s := scenes[i]
	fps := m.FPS
	a := m.clamp(int(math.Round(s.Start * fps)))
	e := min(m.Frames, int(math.Round(s.End*fps)))
	// The next scene's change, when it is a fade or a change no move
	// explains, is no camera move: leave its frames out.
	fade := e
	if i+1 < len(scenes) {
		switch next := scenes[i+1]; next.Kind {
		case KindDissolve, KindCrossfade, KindChange:
			fade = max(a, min(e, next.first))
		}
	}
	if e <= a {
		return []CameraMove{}
	}
	// One label per frame of the scene, from the steps around it.
	steps := e - a - 1 // steps a..e-2 lie inside the scene
	labels := make([]string, e-a)
	rates := make([][3]float64, e-a)
	w := int(math.Round(cameraSmooth * fps))
	l := m.spanFrames()
	// fits says whether the step from frame j to frame j+n is a camera move:
	// the picture barely changes, or the move explains enough of it.
	fits := func(st Step, j, n int) bool {
		if j+n > fade {
			return false
		}
		id := warpDist(m.channels(m.clamp(j), true), m.channels(m.clamp(j+n), true), xform{1, 0, 0}, 1, 0)
		return id < cameraStill || st.D <= (1-cameraExplains)*id
	}
	rate := func(k int) (r [3]float64, ok bool) {
		// The span steps that lie in the scene and start within
		// cameraSmooth of k; frame steps where the scene is too short.
		lo, hi := max(a, k-w), min(e-1-l, k+w-l)
		per, from := l, m.Spans
		if hi < lo {
			lo, hi, per, from = max(a, k-w), min(a+steps-1, k+w), 1, m.Motion
		}
		n := 0
		for j := lo; j <= hi; j++ {
			st := from[j]
			if !fits(st, j, per) {
				continue
			}
			r[0] += st.X
			r[1] += st.Y
			r[2] += math.Log(st.S)
			n += per
		}
		if n == 0 {
			return r, hi < lo
		}
		// A step's shift is where the later frame's pixel was: a shift to
		// the right is the picture moving left, the camera panning right.
		f := float64(n)
		return [3]float64{r[0] / f / rgbW * 100 * fps, r[1] / f / rgbH * 100 * fps, -r[2] / f * 100 * fps / 2}, true
	}
	for i := range labels {
		r, ok := rate(a + i)
		rates[i] = r
		if ok {
			labels[i] = moveOf(r[0], r[1], r[2])
		}
	}
	// Runs of one label, short ones joined to the longer neighbour.
	type run struct {
		lo, hi int // frames, [lo, hi)
		move   string
	}
	var runs []run
	for i, l := range labels {
		if len(runs) > 0 && runs[len(runs)-1].move == l {
			runs[len(runs)-1].hi = i + 1
			continue
		}
		runs = append(runs, run{i, i + 1, l})
	}
	minRun := int(math.Round(cameraMinRun * fps))
	for len(runs) > 1 {
		// Stretches with no camera move to read go first, whatever their
		// length; then the shortest.
		k := slices.IndexFunc(runs, func(r run) bool { return r.move == "" })
		for i, r := range runs {
			if k < 0 && r.hi-r.lo < minRun || k >= 0 && runs[k].move != "" && r.hi-r.lo < runs[k].hi-runs[k].lo && r.hi-r.lo < minRun {
				k = i
			}
		}
		if k < 0 {
			break
		}
		into := k - 1
		if k == 0 || k+1 < len(runs) && runs[k+1].hi-runs[k+1].lo > runs[k-1].hi-runs[k-1].lo {
			into = k + 1
		}
		runs[into].lo, runs[into].hi = min(runs[into].lo, runs[k].lo), max(runs[into].hi, runs[k].hi)
		runs = slices.Delete(runs, k, k+1)
		// Neighbours with one move now join.
		for i := 1; i < len(runs); i++ {
			if runs[i].move == runs[i-1].move {
				runs[i-1].hi = runs[i].hi
				runs = slices.Delete(runs, i, i+1)
				i--
			}
		}
	}
	out := make([]CameraMove, len(runs))
	for i, r := range runs {
		// How far: the rates over its frames, each 1/fps seconds.
		var pan, tilt, zoom float64
		for i := r.lo; i < r.hi; i++ {
			pan += rates[i][0] / fps
			tilt += rates[i][1] / fps
			zoom += rates[i][2] / fps
		}
		amount := 0.0
		switch r.move {
		case MovePanLeft, MovePanRight:
			amount = math.Abs(pan)
		case MoveTiltUp, MoveTiltDown:
			amount = math.Abs(tilt)
		case MovePushIn, MovePullOut:
			amount = (math.Exp(math.Abs(zoom)*2/100) - 1) * 100
		case MoveDrift:
			amount = math.Hypot(pan, tilt)
		case "":
			r.move = MoveUnclear
		}
		runs[i] = r
		out[i] = CameraMove{From: sec3(float64(a+r.lo) / fps), To: sec3(float64(a+r.hi) / fps), Move: r.move, Amount: math.Round(amount*10) / 10}
	}
	out[0].From = sec3(s.Start)
	out[len(out)-1].To = sec3(s.End)
	return out
}

// moveOf names a move from its rates (see the comment at the top).
func moveOf(pan, tilt, zoom float64) string {
	type part struct {
		rate      float64
		pos, negv string
	}
	parts := []part{{pan, MovePanRight, MovePanLeft}, {tilt, MoveTiltDown, MoveTiltUp}, {zoom, MovePushIn, MovePullOut}}
	slices.SortFunc(parts, func(x, y part) int { return cmpDesc(math.Abs(x.rate), math.Abs(y.rate)) })
	top := math.Abs(parts[0].rate)
	switch {
	case top < holdRate:
		return MoveHold
	case math.Abs(parts[1].rate) >= driftShare*top:
		return MoveDrift
	case parts[0].rate > 0:
		return parts[0].pos
	}
	return parts[0].negv
}

func sec3(x float64) float64 { return math.Round(x*1000) / 1000 }
