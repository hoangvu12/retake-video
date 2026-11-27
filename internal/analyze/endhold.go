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

// EndCard finds the film's end-card candidate (see the comment above): ok
// is false when there is none.
func (m *Measure) EndCard(scenes []Scene) (from, to float64, ok bool) {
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
				return round3(float64(lo) / m.FPS), round3(float64(last+1) / m.FPS), true
			}
			hi = lo
		}
		return 0, 0, false
	}
	return 0, 0, false
}
