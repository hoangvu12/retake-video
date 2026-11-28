package analyze

import (
	"fmt"
	"math"
)

// How far a push or pull scales (ours), and a move running on past the
// span a scene change measured.
//
// A push or pull's factor is the chain of fineW x fineH fits of the whole
// frame (or of the part that scales) from each frame to the next: one frame
// apart, each step scales little, so the fit follows even a fast push that
// the 32x18 steps (see Step) read short. The scene table's push or pull and
// the camera row over it give the same span and this one factor.
//
// A subject the camera pushes towards can grow faster than the frame (a
// rocket stage flying at the lens while the planet behind it grows less).
// The fastest-growing part is the chain, step by step, of the most any tile
// (of the 4x3 grid, with detail) grows among those its own fit explains
// partExplains of the change of; it is reported when it grows partFaster
// times the frame's factor or more. Only a push has one: as a picture
// grows, what each tile shows stays in it and spreads out, but as it
// shrinks new picture comes into every tile from its edges, and a tile's
// own fit of that goes astray.
//
// Measured on Stampede: over 20.83-21.79 s the frame grows about 2.8x by its
// chain (the 32x18 steps read 2.2x; by eye 3-3.5x) and its fastest part
// 4.5x (the rocket stage, by eye 5.4x: 140 to 750 px wide); its push into
// the next scene, 14.75-15.25 s, grows the frame 3.4x (by eye 3-4x), its
// fastest part no faster. Codex's phone grows 1.9x at 3.8-4.7 s (by eye
// 1.85x), its fastest tile 2.2x, within partFaster of it; its pull-back at
// 14.83-15.30 s shrinks the frame to 0.61x (the phone, by eye, to 0.55x).
const (
	partExplains = 0.5
	partFaster   = 1.25
)

// allTiles are the boxes of every tile of the grid.
func allTiles() []box {
	var all [tilesX * tilesY]bool
	for t := range all {
		all[t] = true
	}
	return boxesOf(all)
}

// chainFit is fineSearch from a to b over boxes, then a finer pass around
// its best (scale steps of a quarter of its last, shifts of 0.05 px): a
// slow push or pull scales by under 1% a frame, about fineSearch's last
// step, and a chain of frame-to-frame fits must not round it away.
func chainFit(a, b []float64, boxes []box) (xform, float64) {
	bt, best := fineSearch(a, b, boxes, xform{1, 0, 0}, regionScale, fineReach)
	c := bt
	for ks := -4; ks <= 4; ks++ {
		s := c.s * (1 + regionScale/16/2/4*float64(ks))
		for dx := c.dx - 0.1; dx <= c.dx+0.1+1e-9; dx += 0.05 {
			for dy := c.dy - 0.1; dy <= c.dy+0.1+1e-9; dy += 0.05 {
				t := xform{s, dx, dy}
				if d := fineDist(a, b, t, boxes); d < best {
					best, bt = d, t
				}
			}
		}
	}
	return bt, best
}

// scaleOf chains the fits of boxes (nil: every tile) from each analysis
// frame of [lo, hi) to the next (leaving out step skip, -1 for none; see
// the comment above): frame is how the picture in boxes scales (2 for
// growing 2x, 0.5 for shrinking to half), part how far its fastest-growing
// part grows when it grows (1 when it shrinks).
func (m *Measure) scaleOf(lo, hi, skip int, boxes []box) (frame, part float64) {
	if boxes == nil {
		boxes = allTiles()
	}
	type step struct{ whole, part float64 }
	var steps []step
	logF := 0.0
	for k := max(0, lo); k < hi && k+1 < m.Frames; k++ {
		if k == skip {
			continue
		}
		a, b := m.fineFrame(k), m.fineFrame(k+1)
		st, _ := chainFit(a, b, boxes)
		s := step{whole: -math.Log(st.s)}
		logF += s.whole
		for i := range tilesX * tilesY {
			t := []box{fineTile(i)}
			if fineTex(a, t[0]) < fineTexture {
				continue
			}
			ts, td := fineSearch(a, b, t, xform{1, 0, 0}, regionScale, fineReach)
			if td <= (1-partExplains)*fineDist(a, b, xform{1, 0, 0}, t) {
				s.part = max(s.part, -math.Log(ts.s))
			}
		}
		steps = append(steps, s)
	}
	if logF <= 0 {
		return math.Exp(logF), 1
	}
	logP := 0.0
	for _, s := range steps {
		logP += s.part
	}
	return math.Exp(logF), math.Exp(logP)
}

// scaleWords says how a factor scales the picture: "grows 2.20×", "shrinks
// to 0.75×".
func scaleWords(f float64) string {
	if f < 1 {
		return fmt.Sprintf("shrinks to %.2f×", f)
	}
	return fmt.Sprintf("grows %.2f×", f)
}

// scaleAmount is a factor as CameraMove's Amount: its change of scale in %
// (a factor of 2.2 or 1/2.2 is 120).
func scaleAmount(f float64) float64 {
	if f <= 0 {
		return 0
	}
	return (max(f, 1/f) - 1) * 100
}

// partWords says, when the fastest-growing part grows partFaster times the
// frame or more (see the comment above), how far, as a clause for a row's
// note; "" otherwise.
func partWords(frame, part float64) string {
	if frame <= 1 || part < partFaster*frame {
		return ""
	}
	return fmt.Sprintf("; its fastest-growing part %s, so the subject may grow more than the frame (the frame's factor is a lower bound for it)", scaleWords(part))
}

// A move a scene change measured (a slide, whip, push or pull) can run on
// past the span the scene table gives it, easing to a stop in the next
// scene. From the span's end, each step of spanFrames that carries the
// whole frame on the same way (fitted at fineW x fineH, explaining
// cameraExplains of the step's change) by keepTravel % of the frame (for a
// pan or tilt) or settleScale (for a push or pull) or more is that move
// still running. Measured on Codex: after its slide up at 6.07-6.50 s the
// picture rises 9.3 % then 3 % more by 6.9 s; after its pull-back at
// 14.83-15.30 s it shrinks 0.96x more by 15.5 s.
const keepTravel = 1.0 // % of the frame a step

// keepsGoing is the analysis frame where move, running at frame start,
// stops (see the comment above), up to limit: start when it doesn't run on.
// travel is how far a pan or tilt goes on, in % of the frame's width or
// height (0 for a push or pull).
func (m *Measure) keepsGoing(start, limit int, move string) (end int, travel float64) {
	per := m.spanFrames()
	all := allTiles()
	end = start
	for k := start; k+per <= limit; k += per {
		a, b := m.fineFrame(k), m.fineFrame(k+per)
		st, d := fineSearch(a, b, all, xform{1, 0, 0}, regionScale, fineReach)
		if d > (1-cameraExplains)*fineDist(a, b, xform{1, 0, 0}, all) || !sameWay(move, st) {
			break
		}
		end = k + per
		switch move {
		case MovePanLeft, MovePanRight:
			travel += math.Abs(st.dx) / fineW * 100
		case MoveTiltUp, MoveTiltDown:
			travel += math.Abs(st.dy) / fineH * 100
		}
	}
	return end, travel
}

// sameWay says whether the whole frame's fit t (from one frame to a later
// one) makes move: a push-in grows the picture, a pull-out shrinks it, a
// pan or tilt carries it along its axis (more than across) by keepTravel %.
func sameWay(move string, t xform) bool {
	x, y := t.dx/fineW*100, t.dy/fineH*100
	along := map[string]float64{MovePanRight: x, MovePanLeft: -x, MoveTiltDown: y, MoveTiltUp: -y}
	switch move {
	case MovePushIn:
		return -math.Log(t.s) >= settleScale
	case MovePullOut:
		return math.Log(t.s) >= settleScale
	case MovePanLeft, MovePanRight:
		return along[move] >= keepTravel && math.Abs(x) >= math.Abs(y)
	case MoveTiltUp, MoveTiltDown:
		return along[move] >= keepTravel && math.Abs(y) >= math.Abs(x)
	}
	return false
}
