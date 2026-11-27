package analyze

import (
	"math"
	"slices"
)

// EndHoldSeconds is how long the film's last picture must hold to read as
// an end-card candidate.
const EndHoldSeconds = 1.0

// The end-card candidate (ours): the last held picture that isn't plain.
// In the last scene that isn't one plain colour throughout (a black or
// blank ending is passed over), a frame holds when it isn't plain and its
// camera row (see Camera) is no move of the frame or of part of it; a run
// of held frames holds when each step between them changes the picture by
// under endCalm (as Whole: a logo glowing or pulsing in place holds; a cut
// or a new picture arriving does not). The candidate is the last such run
// lasting EndHoldSeconds or more that ends
// within endTail seconds of the scene's last picture (a ring shrinking away
// just before black is part of the sign-off), and runs to that picture's
// end. A film whose last picture moves has none.
//
// Measured on three launch films: Stampede's horse-in-ring emblem changes
// by 0.5-1.7 a frame as it glows (22.46-25.0 s), shrinks away by 6-12 a
// frame over 25.0-25.25 s, then black from 25.33 s; Codex's logo arrives
// at 62.4 s (3.8 for one frame) and settles under 1.1; Timeless ends
// sliding its cards (a layer move).
const (
	endCalm = 2.0
	endTail = 0.5 // seconds
)

// EndHold is the film's end-card candidate, From to To seconds, and the
// scale-in (or move into place) just before it, nil for none.
type EndHold struct {
	From, To float64
	ScaleIn  *ScaleIn
}

// ScaleIn is the picture growing or shrinking (Scale, 1.8 for 1.8x; 1 when
// it only moves into place) from From to To seconds, where it holds.
type ScaleIn struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Scale float64 `json:"scale"`
}

// The candidate starts where the picture stops changing: a held run whose
// picture still grows, shrinks or moves into place (each step under endCalm,
// as a logo scaling in slowly is) starts where the last step of spanFrames
// that moves (see settles) ends, at the first frame of that step that fits
// the run's last frame with no move. A step moves when it scales by
// settleScale or more (|log|: a scale fit's own jitter is under it) or
// shifts by settleTravel % of the frame. Measured on Codex: its logo grows
// 1.6x from 62.43 to 62.83 s by 0.4-1.1 a frame, then by under 1% more
// (fitted 0.99x, one step of the fit) as it holds.
const (
	settleScale  = 0.01 // |log scale| a step moves by
	settleTravel = 0.3  // % of the frame a step's shift moves by
	settleMin    = 1.1
)

// movesBetween says whether the whole frame moves from analysis frame i to j by
// settleScale or settleTravel, and its fitted move.
func (m *Measure) movesBetween(i, j int) (bool, xform) {
	var all [tilesX * tilesY]bool
	for t := range all {
		all[t] = true
	}
	boxes := boxesOf(all)
	st, _ := fineSearch(m.fineFrame(i), m.fineFrame(j), boxes, xform{1, 0, 0}, regionScale, fineReach)
	return math.Abs(math.Log(st.s)) >= settleScale || travel(xform{1, st.dx, st.dy}, boxes) >= settleTravel, st
}

// settles is the first frame of [lo, ref] from which the picture holds
// still to ref (see the comment above), and how it scaled before it: lo
// when it never moves, or when it moves other than by settling (steps that
// move after a still one, or a total move under settleMin or layerTravel:
// a glow or pulse jitters the fit).
func (m *Measure) settles(lo, ref int) (int, xform) {
	per := m.spanFrames()
	id := xform{1, 0, 0}
	lead, tot, prev, still := -1, id, id, false
	for k := lo; k < ref; k += per {
		mv, st := m.movesBetween(k, min(ref, k+per))
		switch {
		case mv && still:
			return lo, id
		case mv:
			lead, prev, tot = k, tot, tot.then(st)
		default:
			still = true
		}
	}
	var all [tilesX * tilesY]bool
	for t := range all {
		all[t] = true
	}
	if lead < 0 || math.Abs(math.Log(tot.s)) < math.Log(settleMin) && travel(tot, boxesOf(all)) < layerTravel {
		return lo, id
	}
	// The first frame from the last step that moves that fits the run's
	// last with no move.
	// Its whole scale: the steps before the last that moves, then that one
	// to where it holds.
	f := lead
	for f < ref {
		if mv, _ := m.movesBetween(f, ref); !mv {
			break
		}
		f++
	}
	_, st := m.movesBetween(lead, f)
	return f, prev.then(st)
}

// EndCard finds the film's end-card candidate (see the comment above): ok
// is false when there is none.
func (m *Measure) EndCard(scenes []Scene) (EndHold, bool) {
	for s := len(scenes) - 1; s >= 0; s-- {
		a := m.clamp(int(scenes[s].Start*m.FPS + 0.5))
		e := min(m.Frames, int(scenes[s].End*m.FPS+0.5))
		last := -1 // the scene's last picture that isn't plain
		for i := e - 1; i >= a && last < 0; i-- {
			if !m.plain(i) {
				last = i
			}
		}
		if last < 0 {
			continue
		}
		cam := m.Camera(scenes, s)
		moves := func(i int) bool {
			t := float64(i) / m.FPS
			k := slices.IndexFunc(cam, func(c CameraMove) bool { return t >= c.From && t < c.To })
			return k >= 0 && cam[k].Move != MoveHold && cam[k].Move != MoveUnclear
		}
		tail := int(math.Round(endTail * m.FPS))
		need := int(math.Round(EndHoldSeconds * m.FPS))
		held := func(i int) bool { return !m.plain(i) && !moves(i) }
		// Runs of held frames [lo, hi), each step between them calm, latest
		// first.
		for hi := last + 1; hi > a && hi >= last+1-tail; {
			if !held(hi - 1) {
				hi--
				continue
			}
			lo := hi - 1
			for lo > a && held(lo-1) && m.Whole[lo-1] < endCalm {
				lo--
			}
			if hi-lo >= need {
				out := EndHold{From: round3(float64(lo) / m.FPS), To: round3(float64(last+1) / m.FPS)}
				if f, t := m.settles(lo, hi-1); f > lo {
					if hi-f < need {
						// It never holds long enough once settled.
						return EndHold{}, false
					}
					out.ScaleIn = &ScaleIn{From: out.From, To: round3(float64(f) / m.FPS), Scale: math.Round(100/t.s) / 100}
					out.From = out.ScaleIn.To
				}
				return out, true
			}
			hi = lo
		}
		return EndHold{}, false
	}
	return EndHold{}, false
}
