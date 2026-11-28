package analyze

import (
	"math"
	"slices"

	"github.com/hoangvu12/retake-video/internal/ff"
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
// it only moves into place) from From to To seconds, where it holds. By
// says what Scale measures: "content", the box of what stands out from a
// plain ground (FromBox at From, ToBox at To; see contentBox), or "frame",
// the whole frame's fit.
type ScaleIn struct {
	From    float64 `json:"from"`
	To      float64 `json:"to"`
	Scale   float64 `json:"scale"`
	By      string  `json:"by"`
	FromBox *Box    `json:"fromBox,omitempty"`
	ToBox   *Box    `json:"toBox,omitempty"`
}

// Box is a rectangle of the frame: X and W in % of its width, Y and H in %
// of its height.
type Box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// On a plain ground the scale-in is the growth of what stands out from it
// (a logo, a wordmark), not the whole frame's fit, which a mark turning or
// changing shape as it grows reads short. The ground is plain when
// groundPlain of the pixels within groundRing px of the edge of a stillW x
// stillH still lie within groundTol (on every channel) of their median; a
// pixel stands out when it differs from that by over contentTol on some
// channel, and the box spans the rows and columns with contentMin such
// pixels, clear of that edge. The scale is the geometric mean of the box's
// growth in width and in height. Measured on Codex: its logo grows from
// 8.3 x 8.9 % to 14.5 x 15.3 % of the frame (1.73x; by eye 8.15 x 8.6 % to
// 14.44 x 15.4 %, 1.8x) over 62.43-62.83 s, the whole frame's fit 1.46x.
const (
	groundRing  = 4
	groundTol   = 16.0
	groundPlain = 0.95
	contentTol  = 48.0
	contentMin  = 2
)

// contentBox is the box of what stands out from the plain ground of
// analysis frame k (see the comment above); ok is false when the ground
// isn't plain, nothing stands out, or the still can't be read.
func (m *Measure) contentBox(k int) (Box, bool) {
	b, _, ok := m.content(k)
	return b, ok
}

// content is contentBox with the content's ink: the sum, over the box, of
// how far each pixel that differs from the ground by over groundTol does
// so. Ink grows with the content's area, to a fraction of a pixel, and a
// mark turning keeps it.
func (m *Measure) content(k int) (Box, float64, bool) {
	if m.src == "" {
		return Box{}, 0, false
	}
	px, err := ff.Frame(m.src, m.SourceFPS(), m.SourceFrameOf(m.clamp(k)), stillW, stillH)
	if err != nil || len(px) < 3*stillW*stillH {
		return Box{}, 0, false
	}
	ring := func(x, y int) bool {
		return x < groundRing || y < groundRing || x >= stillW-groundRing || y >= stillH-groundRing
	}
	var chans [3][]float64
	for y := range stillH {
		for x := range stillW {
			if ring(x, y) {
				for c := range 3 {
					chans[c] = append(chans[c], float64(px[3*(y*stillW+x)+c]))
				}
			}
		}
	}
	var ground [3]float64
	for c := range 3 {
		ground[c] = median(chans[c])
	}
	off := func(p int) float64 {
		d := 0.0
		for c := range 3 {
			d = max(d, math.Abs(float64(px[3*p+c])-ground[c]))
		}
		return d
	}
	plain, n := 0, 0
	rows, cols := make([]int, stillH), make([]int, stillW)
	for y := range stillH {
		for x := range stillW {
			d := off(y*stillW + x)
			if ring(x, y) {
				n++
				if d <= groundTol {
					plain++
				}
			}
			if d > contentTol {
				rows[y]++
				cols[x]++
			}
		}
	}
	if float64(plain) < groundPlain*float64(n) {
		return Box{}, 0, false
	}
	span := func(v []int) (int, int) {
		lo, hi := -1, -1
		for i, c := range v {
			if c >= contentMin {
				if lo < 0 {
					lo = i
				}
				hi = i
			}
		}
		return lo, hi
	}
	x0, x1 := span(cols)
	y0, y1 := span(rows)
	if x0 < groundRing || y0 < groundRing || x1 >= stillW-groundRing || y1 >= stillH-groundRing {
		return Box{}, 0, false
	}
	ink := 0.0
	for y := max(0, y0-2); y <= min(stillH-1, y1+2); y++ {
		for x := max(0, x0-2); x <= min(stillW-1, x1+2); x++ {
			if d := off(y*stillW + x); d > groundTol {
				ink += d
			}
		}
	}
	r1 := func(v float64) float64 { return math.Round(v*10) / 10 }
	return Box{X: r1(100 * float64(x0) / stillW), Y: r1(100 * float64(y0) / stillH),
		W: r1(100 * float64(x1-x0+1) / stillW), H: r1(100 * float64(y1-y0+1) / stillH)}, ink, true
}

// An eased scale-in can keep growing, slower and slower, long after its
// fast part: each step then moves by under settleScale, but the mark is
// not yet its final size. On a plain ground the end card holds from the
// first frame, from where the picture settles, whose content (see content)
// keeps its size for sizeStay seconds after: its linear size, the square
// root of its ink, within sizeHold, and its box within a pixel (of a
// stillW x stillH still) on each side. Measured forward, so a mark that
// shrinks away just before black (Stampede's emblem, 25.0-25.25 s) is no
// final size. The frames before count as the scale-in only when the
// content at the run's start is the held content scaled (its box's width
// and height off by the same factor, within sizeAspect as |log|, and by
// sizeHold or more): content that changes otherwise (a line arriving under
// a logo, a glow) is no scale-in. Measured on Codex: its logo is 8.15 % of
// the width at 62.43 s, 14.4 % at 62.83, 15.0 % at 62.93 and 15.6 % from
// about 63.2 s, where it holds.
const (
	sizeHold   = 0.005
	sizeStay   = 0.3 // seconds
	sizeAspect = 0.1
)

// contentHold is the first frame of [from, ref] from which the content
// keeps its size (see the comment above), the run starting at lo; from
// when the ground isn't plain, the content never keeps its size, or what
// comes before is no scale-in.
func (m *Measure) contentHold(lo, from, ref int) int {
	type got struct {
		b   Box
		ink float64
		ok  bool
	}
	seen := map[int]got{}
	at := func(k int) got {
		g, ok := seen[k]
		if !ok {
			g.b, g.ink, g.ok = m.content(k)
			g.ok = g.ok && g.b.W > 0 && g.b.H > 0 && g.ink > 0
			seen[k] = g
		}
		return g
	}
	px := [2]float64{100.0 / stillW, 100.0 / stillH}
	same := func(a, b got) bool {
		return a.ok && b.ok && math.Abs(a.b.W-b.b.W) <= px[0]+0.1 && math.Abs(a.b.H-b.b.H) <= px[1]+0.1 &&
			math.Abs(math.Sqrt(a.ink/b.ink)-1) <= sizeHold
	}
	stay := max(1, int(math.Round(sizeStay*m.FPS)))
	per := max(1, m.spanFrames())
	hold := -1
	for k := from; k+stay <= ref && hold < 0; k++ {
		g := at(k)
		if !g.ok {
			continue
		}
		hold = k
		for j := k + per; j <= k+stay; j = min(j+per, k+stay+1) {
			if !same(g, at(j)) {
				hold = -1
				break
			}
		}
	}
	if hold <= from {
		return from
	}
	a, h := at(lo), at(hold)
	if !a.ok || math.Abs(math.Log(a.b.W/h.b.W)-math.Log(a.b.H/h.b.H)) >= sizeAspect || same(a, h) {
		return from
	}
	return hold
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
// is false when there is none (kept in derived.json: see memo).
func (m *Measure) EndCard(scenes []Scene) (EndHold, bool) {
	var r struct {
		Hold EndHold
		OK   bool
	}
	m.memo("endcard", scenesKey(scenes), &r, func() { r.Hold, r.OK = m.endCard(scenes) })
	return r.Hold, r.OK
}

func (m *Measure) endCard(scenes []Scene) (EndHold, bool) {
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
				f, t := m.settles(lo, hi-1)
				if hi-f < need {
					// It never holds long enough once settled.
					return EndHold{}, false
				}
				// The content's slow tail may run on into the last
				// EndHoldSeconds: the run as a whole held, so it stands.
				if c := m.contentHold(lo, f, hi-1); c > f {
					f = c
				}
				if f > lo {
					out.ScaleIn = &ScaleIn{From: out.From, To: round3(float64(f) / m.FPS), Scale: math.Round(100/t.s) / 100, By: "frame"}
					if b0, ok := m.contentBox(lo); ok && b0.W > 0 && b0.H > 0 {
						if b1, ok := m.contentBox(f); ok {
							c := out.ScaleIn
							c.Scale, c.By, c.FromBox, c.ToBox = math.Round(100*math.Sqrt(b1.W/b0.W*b1.H/b0.H))/100, "content", &b0, &b1
						}
					}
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
