package analyze

import (
	"fmt"
	"math"
)

// Telling transitions apart (ours), by evidence.
//
// A transition began where the picture started changing faster than the
// shot did before it, by fromShare of the way from that rate to the
// transition's own median rate (whole luma change per frame), looking back
// from where it was found to start, at most burstMaxSeconds before it
// settles and no further than the scene before it began.
//
// Its kind needs evidence, judged in this order over its frames:
//   - dissolve: it passes through a plain ground (see plain), begun where
//     the picture's spread (see spread) started falling by fadeStep or more
//     a frame;
//   - dissolve, too: the picture holds a frame or more (changing under
//     settleCalm) on a soft ground with no detail, under groundSharp
//     sharpness along both axes (see sharpness), as a backdrop does with
//     everything faded off it;
//   - cut: the picture changed within one frame; or, inside a longer change,
//     one frame's change stands alone (a cut inside a move): the camera's
//     step (see Step) leaves cutMinD or more unexplained, cutJump times what
//     the steps either side leave, over cutCover of the frame. The scene
//     then starts at that frame, which opens with a cut;
//   - push or pull: the picture scales by pushScale or more in all (the
//     frame-to-frame steps chained), at least scaleAgree of the steps that
//     scale at all scaling the same way, and the move carries the picture
//     through: it explains moveExplains of the change (1 - the steps'
//     unexplained difference over the difference with no move);
//   - whip: strong directional motion blur: somewhere inside it the picture
//     falls to whipBlur of its sharpness (see sharpness) along one axis,
//     against the sharper of the settled pictures either side, and to under
//     whipAniso of what it falls to along the other axis;
//   - slide: the picture moves one way by slideMin 32x18 px or more, at
//     least slideAgree of its path in that one direction, unblurred, and the
//     move explains slideExplains of the change;
//   - crossfade: a double image: the frames between, those at least
//     blendMid of the way from either end picture, are each a blend of the
//     two, leaving at most blendLeft of their distance to the nearer end;
//   - change: none of these is well supported.
//
// Measured on three launch films and the fixtures: Stampede's light-streak
// whip at 7.04 s blurs to 0.50 along x (0.70 along y) and its push-in at
// 15.25 s grows the picture 2.7x with 54% explained; Codex's pull-backs
// scale 1.4-1.5 with 50% explained, each with a lone one-frame jump of 6-8
// (3.7-5 times its neighbours') where the phone's screen swaps; its slides
// move one way only, unblurred, 42-50% explained; its window swaps by
// scale move only part of the frame (under 15% explained) and leave 63% or
// more of their distance between the end pictures (the fixture's fade leaves
// 30%), so they are no crossfade; its
// fade through the purple backdrop at 34.6 s holds two frames at 0.27
// sharpness both ways (pictures 0.42 or more).
const (
	fromShare = 0.5
	fadeStep  = 1.0

	groundSharp = 0.3

	cutMinD  = 4.0
	cutJump  = 3.0
	cutCover = 0.2

	pushScale    = 1.25
	scaleAgree   = 0.75
	moveExplains = 0.35

	whipBlur = 0.75
	// The still for a whip is the frame nearest its middle within blurNear of
	// its least sharpness.
	blurNear  = 1.05
	whipAniso = 0.85

	slideMin      = 1.5
	slideAgree    = 0.7
	slideExplains = 0.25

	blendMid  = 0.2
	blendLeft = 0.45

	// A step scales at all when it scales by more than stepScaled.
	stepScaled = 0.004
	// A scale or slide inside a longer change is named when it is this big.
	innerScale = 1.1
)

// change is how one scene change comes in.
type change struct {
	kind       string
	from       int // the analysis frame where it began
	confidence float64
	evidence   string
	at         int // the analysis frame the evidence names, -1 for none
	// cam is the camera's move the change measured, for the camera table.
	cam camSpan
}

// camSpan is a camera move a scene change measured: move (a Move* value,
// "" for none) over analysis frames [a, e), the step skip (-1: none) left
// out of its amount, a note for its camera row, and for a push or pull the
// factor the scene table gives it (see scaleOf; 0 for none), over the span
// its evidence names; amount, when over 0, is how far it goes as a
// CameraMove's Amount (a move running on past a scene change's span).
type camSpan struct {
	move   string
	a, e   int
	skip   int
	note   string
	factor float64
	amount float64
}

// transition returns how the change at boundary b comes in; prev is the
// frame the scene before it starts at, minLen the shortest scene in frames.
// A cut found inside a move moves b to the cut and makes it hard.
func (m *Measure) transition(b *boundary, prev, minLen int) change {
	if b.hard {
		return change{KindCut, b.frame, 1, "the picture changed in one frame across most of it", -1, camSpan{}}
	}
	w := m.Whole
	from := max(prev+1, min(b.first, b.frame-1))
	// The shot's own motion before the change, half a second to a second
	// before where it was found to start.
	ctx := int(math.Round(burstContext * m.FPS))
	bg := settleCalm
	if lo, hi := max(prev, from-1-ctx), max(prev, from-1-ctx/2); hi > lo {
		bg = max(bg, median(w[lo:hi]))
	}
	level := max(settleCalm, bg+fromShare*(median(w[from-1:b.frame])-bg))
	limit := max(prev+1, b.frame-int(math.Round(burstMaxSeconds*m.FPS)))
	for from > limit && w[from-2] > level {
		from--
	}
	ground := -1 // the first plain frame of the change
	for f := min(from, b.first); f <= b.frame && ground < 0; f++ {
		if m.plain(f) {
			ground = f
		}
	}
	if b.blank && ground < 0 {
		ground = b.frame
	}
	if b.dip || ground >= 0 {
		// It began where the picture started fading to the ground: its
		// spread falling frame by frame (a drifting camera keeps it level).
		if ground < 0 {
			ground = from
		}
		from = ground
		for from > limit && m.spread(from-1) > m.spread(from)+fadeStep {
			from--
		}
		// Its evidence is the plainest frame of the ground, by its mean
		// spread (a veil fading to it is plain too, but less so).
		at := ground
		for f := ground; f <= b.frame; f++ {
			if m.plain(f) && (!m.plain(at) || m.meanSpread(f) < m.meanSpread(at)) {
				at = f
			}
		}
		return change{KindDissolve, from, 0.9, fmt.Sprintf("the picture passes through a plain ground (at %s s)", m.secs(at)), at, camSpan{}}
	}
	if b.frame-from < 2 {
		return change{KindCut, b.frame, 0.9, "the picture changed within one frame", -1, camSpan{}}
	}
	a, e := from-1, b.frame
	if g := m.softGround(a, e); g >= 0 {
		return change{KindDissolve, from, 0.75, fmt.Sprintf("the picture fades through a soft ground with no detail, held at %s s", m.secs(g)), g, camSpan{}}
	}
	mv := m.motionOf(a, e, -1)
	if k := m.loneJump(a, e); k >= 0 && k+1-prev >= minLen {
		inner := m.motionOf(a, e, k)
		if inner.scale() >= innerScale {
			inner.factor, _ = m.scaleOf(a, e, k, nil)
		}
		b.frame, b.hard = k+1, true
		ch := change{KindCut, k + 1, 0.85, fmt.Sprintf("a one-frame change at %s s (%.0f%% of the frame) inside %s over %s–%s s",
			m.secs(k+1), 100*m.Cover[k], inner.describe(), m.secs(a+1), m.secs(e)), -1, camSpan{}}
		if mv := inner.cameraMove(); mv != "" {
			ch.cam = camSpan{move: mv, a: a + 1, e: e, skip: k,
				note: fmt.Sprintf("the move the cut at %s s sits inside, as the scene table measures", m.secs(k+1))}
			if scaleMove(mv) && inner.factor > 0 {
				ch.cam.factor = inner.factor
				ch.cam.note += fmt.Sprintf(": the picture %s over %s–%s s", scaleWords(inner.factor), m.secs(a+1), m.secs(e))
			}
		}
		return ch
	}
	span := fmt.Sprintf("over %s–%s s", m.secs(a+1), m.secs(e))
	mid := (from + e) / 2
	switch {
	case mv.scale() >= pushScale && mv.agree >= scaleAgree && mv.explained >= moveExplains:
		mv.factor, _ = m.scaleOf(a, e, -1, nil)
		kind := KindPush
		if mv.logS > 0 {
			kind = KindPull
		}
		c := 0.4 + 0.3*min(1, (mv.scale()-1)/0.5) + 0.3*min(1, mv.explained/0.6)
		cam := MovePushIn
		if kind == KindPull {
			cam = MovePullOut
		}
		return change{kind, from, round2(c), fmt.Sprintf("the picture %s by a whole-frame fit %s, carried through: the move explains %.0f%% of the change",
			mv.scaling(), span, 100*mv.explained), mid, m.intoNext(cam, kind, from, e, mv)}
	}
	bl := m.blurOf(a, e)
	if bl.ratio <= whipBlur && bl.ratio <= whipAniso*bl.other {
		c := 0.5 + 0.5*min(1, (whipBlur-bl.ratio)/0.3)
		// The whip's way along its blur, from the whole frame's fit when it
		// moves the picture that way by slideMin or more; too blurred to
		// tell otherwise.
		var cam camSpan
		switch way := map[string]float64{"x": mv.sx, "y": mv.sy}[bl.axis]; {
		case math.Abs(way) < slideMin:
			cam = camSpan{move: MoveUnclear, a: from, e: e, skip: -1, note: fmt.Sprintf(
				"the whip into the next scene, as the scene table measures: a fast move blurred along %s, too blurred to tell which way it goes", bl.axis)}
		case bl.axis == "x" && way > 0:
			cam = m.intoNext(MovePanRight, KindWhip, from, e, mv)
		case bl.axis == "x":
			cam = m.intoNext(MovePanLeft, KindWhip, from, e, mv)
		case way > 0:
			cam = m.intoNext(MoveTiltDown, KindWhip, from, e, mv)
		default:
			cam = m.intoNext(MoveTiltUp, KindWhip, from, e, mv)
		}
		return change{KindWhip, from, round2(c), fmt.Sprintf("strong motion blur along %s: the picture falls to %.0f%% of its sharpness along %s (%.0f%% along the other axis) %s",
			bl.axis, 100*bl.ratio, bl.axis, 100*bl.other, span), bl.at, cam}
	}
	// Whole-frame fits of moves that fill part of the frame misjudge their
	// size, so a slide's evidence names its direction only.
	if mv.shift() >= slideMin && mv.straight() >= slideAgree && mv.explained >= slideExplains && bl.ratio > whipBlur {
		c := 0.3 + 0.3*min(1, mv.straight()) + 0.3*min(1, mv.explained/0.6) + 0.1*min(1, mv.shift()/4)
		return change{KindSlide, from, round2(c), fmt.Sprintf("the picture moves %s %s without blur, carried through: the move explains %.0f%% of the change",
			mv.direction(), span, 100*mv.explained), mid, m.intoNext(slideMove(mv.direction()), KindSlide, from, e, mv)}
	}
	if r, o, ok := m.regionScale(a, e, mv.explained); ok {
		c := 0.4 + 0.3*min(1, (math.Exp(r.path())-1)/0.5) + 0.3*min(1, r.explained/0.6)
		ev := fmt.Sprintf("part of the frame scales: %s %s %s, carried through: its own fit explains %.0f%% of its change, the whole frame's move %.0f%%",
			r.name(), r.way(), span, 100*r.explained, 100*mv.explained)
		if o != nil {
			ev += fmt.Sprintf("; %s %s (%.0f%% explained)", o.name(), o.way(), 100*o.explained)
		}
		// The rest is not measured to hold: a part that moves or scales
		// less than a part is told may still.
		note := fmt.Sprintf("part of the frame scales into the next scene: %s %s, as the scene table measures; the rest is not measured to hold (it may move or scale less)", r.name(), r.way())
		if o != nil {
			note = fmt.Sprintf("parts of the frame scale into the next scene: %s %s while %s %s, as the scene table measures", r.name(), r.way(), o.name(), o.way())
		}
		return change{KindScale, from, round2(c), ev, mid, camSpan{move: MoveLayer, a: from, e: e, skip: -1, note: note}}
	}
	if left, even, ok := m.blendLeft(a, e); ok && left <= blendLeft {
		c := 0.6 + 0.4*min(1, (blendLeft-left)/blendLeft)
		return change{KindCrossfade, from, round2(c), fmt.Sprintf("a double image: the frames between are blends of the pictures before and after (%.0f%% left over) %s", 100*left, span), even, camSpan{}}
	}
	return change{KindChange, from, 0.3, fmt.Sprintf("no move, blur or blend explains it: %.0f%% of the frame changed, the camera's move explains %.0f%% of it (%s) %s",
		100*m.cellCover(a, e), 100*mv.explained, mv.describe(), span), mid, camSpan{}}
}

// secs is analysis frame i's time as its still is labelled.
func (m *Measure) secs(i int) string {
	return fmt.Sprintf("%.3f", m.FrameSeconds(m.SourceFrameOf(m.clamp(i))))
}

func round2(x float64) float64 { return math.Round(x*100) / 100 }

// moveFacts is the camera's move over a stretch of frames, its steps
// chained (see Step).
type moveFacts struct {
	logS float64 // the steps' log scales summed: > 0 the picture shrinks
	// factor is how the picture scales by the chain of fine fits (see
	// scaleOf), 0 when not measured: what scaling reports when set.
	factor    float64
	agree     float64 // of the steps that scale at all, the share scaling as logS does
	sx, sy    float64 // the steps' shifts summed, 32x18 px: > 0 the picture moves left, up
	path      float64 // the steps' shift lengths summed
	explained float64 // the share of the change the move explains
}

func (f moveFacts) scale() float64    { return math.Exp(math.Abs(f.logS)) }
func (f moveFacts) shift() float64    { return math.Hypot(f.sx, f.sy) }
func (f moveFacts) straight() float64 { return f.shift() / max(f.path, 1e-9) }

// scaling says how the picture scales: "grows 2.71x (a push-in)", by the
// whole frame's fit (its factor when measured and going the same way).
func (f moveFacts) scaling() string {
	s := math.Exp(-f.logS)
	if f.factor > 0 && (f.factor > 1) == (s > 1) {
		s = f.factor
	}
	if f.logS > 0 {
		return fmt.Sprintf("shrinks to %.2fx (a pull-back)", s)
	}
	return fmt.Sprintf("grows %.2fx (a push-in)", s)
}

// direction is the way the picture moves on screen.
func (f moveFacts) direction() string {
	if math.Abs(f.sx)/rgbW >= math.Abs(f.sy)/rgbH {
		if f.sx > 0 {
			return "left"
		}
		return "right"
	}
	if f.sy > 0 {
		return "up"
	}
	return "down"
}

// intoNext is the camera move cam over a transition of kind into the next
// scene, frames [from, e), with mv its whole-frame move.
func (m *Measure) intoNext(cam, kind string, from, e int, mv moveFacts) camSpan {
	c := camSpan{move: cam, a: from, e: e, skip: -1,
		note: fmt.Sprintf("the %s into the next scene, as the scene table measures", kind)}
	if scaleMove(cam) {
		// The factor the scene table's evidence gives (see scaling).
		c.factor = math.Exp(-mv.logS)
		if mv.factor > 0 && (mv.factor > 1) == (c.factor > 1) {
			c.factor = mv.factor
		}
		c.note += fmt.Sprintf(": the picture %s over %s–%s s", scaleWords(c.factor), m.secs(from), m.secs(e))
	}
	return c
}

// slideMove is the camera move that makes the picture move dir on screen.
func slideMove(dir string) string {
	return map[string]string{"left": MovePanRight, "right": MovePanLeft, "up": MoveTiltDown, "down": MoveTiltUp}[dir]
}

// cameraMove is the camera move f makes when describe names one (a push,
// a pull or a slide), "" otherwise.
func (f moveFacts) cameraMove() string {
	switch {
	case f.explained < slideExplains:
	case f.scale() >= innerScale && f.agree >= scaleAgree:
		if f.logS > 0 {
			return MovePullOut
		}
		return MovePushIn
	case f.shift() >= slideMin && f.straight() >= slideAgree:
		return slideMove(f.direction())
	}
	return ""
}

// amount is how far f goes as the camera move mv, as a CameraMove's Amount
// (before rounding).
func (f moveFacts) amount(mv string) float64 {
	switch mv {
	case MovePushIn, MovePullOut:
		return (f.scale() - 1) * 100
	case MovePanLeft, MovePanRight:
		return math.Abs(f.sx) / rgbW * 100
	case MoveTiltUp, MoveTiltDown:
		return math.Abs(f.sy) / rgbH * 100
	}
	return 0
}

// describe names the move in a few words.
func (f moveFacts) describe() string {
	switch {
	case f.explained < slideExplains:
	case f.scale() >= innerScale && f.agree >= scaleAgree:
		return "a move where the picture " + f.scaling()
	case f.shift() >= slideMin && f.straight() >= slideAgree:
		return "a move where the picture slides " + f.direction()
	}
	return "a change with no steady camera move"
}

// motionOf chains the camera's steps from frame a to frame e, leaving out
// step skip (-1: none).
func (m *Measure) motionOf(a, e, skip int) moveFacts {
	var f moveFacts
	var pos, neg, unexplained, still float64
	for k := m.clamp(a); k < m.clamp(e) && k < len(m.Motion); k++ {
		if k == skip {
			continue
		}
		st := m.Motion[k]
		ls := math.Log(st.S)
		f.logS += ls
		switch {
		case ls > stepScaled:
			pos++
		case ls < -stepScaled:
			neg++
		}
		f.sx += st.X
		f.sy += st.Y
		f.path += math.Hypot(st.X, st.Y)
		unexplained += st.D
		still += m.stillDist(k)
	}
	if n := pos + neg; n > 0 {
		f.agree = pos / n
		if f.logS < 0 {
			f.agree = neg / n
		}
	}
	if still > 0 {
		f.explained = max(0, 1-unexplained/still)
	}
	return f
}

// stillDist is how much frame k differs from frame k+1 with no move: the
// mean luma difference on softened 32x18 frames, as Step's D.
func (m *Measure) stillDist(k int) float64 {
	return warpDist(m.channels(m.clamp(k), true), m.channels(m.clamp(k+1), true), xform{1, 0, 0}, 1, 0)
}

// loneJump is the step from frame a to e whose change stands alone (see the
// comment at the top), or -1.
func (m *Measure) loneJump(a, e int) int {
	best := -1
	d := func(k int) float64 {
		if k < 0 || k >= len(m.Motion) {
			return 0
		}
		return m.Motion[k].D
	}
	for k := max(0, a); k < e && k < len(m.Motion); k++ {
		if d(k) >= cutMinD && d(k) >= cutJump*max(d(k-1), d(k+1)) && m.Cover[k] >= cutCover && (best < 0 || d(k) > d(best)) {
			best = k
		}
	}
	return best
}

// softGround is a frame between a and e where the picture holds on a
// ground with no detail (see groundSharp), or -1: a dissolve through a soft
// ground, such as a backdrop with everything faded off it.
func (m *Measure) softGround(a, e int) int {
	for k := a + 1; k < e; k++ {
		if m.SharpX[k] <= groundSharp && m.SharpY[k] <= groundSharp && k < len(m.Whole) && m.Whole[k] < settleCalm {
			return k
		}
	}
	return -1
}

// blurFacts is how blurred a change gets: ratio is the least sharpness
// inside it over the sharper end's, along axis ("x" or "y"), the axis where
// it falls most; other is the same along the other axis.
type blurFacts struct {
	axis         string
	ratio, other float64
	at           int // the frame where it is least sharp along axis
}

// blurOf measures the blur inside the change from frame a to frame e: the
// frames between them against the settled pictures, two frames out either
// side.
func (m *Measure) blurOf(a, e int) blurFacts {
	ratio := func(sh []float64) (float64, int) {
		ref := 0.0
		for _, k := range []int{a - 2, a - 1, a, e, e + 1, e + 2} {
			ref = max(ref, sh[m.clamp(k)])
		}
		least, at := math.Inf(1), (a+e)/2
		for k := a + 1; k < e; k++ {
			least = min(least, sh[m.clamp(k)])
		}
		// Of the frames about as blurred as the most, the one nearest the
		// middle.
		for k := a + 1; k < e; k++ {
			if v := sh[m.clamp(k)]; v <= blurNear*least && (at == (a+e)/2 && sh[m.clamp(at)] > blurNear*least || abs(k-(a+e)/2) < abs(at-(a+e)/2)) {
				at = k
			}
		}
		if ref <= 0 || math.IsInf(least, 1) {
			return 1, at
		}
		return least / ref, at
	}
	x, xat := ratio(m.SharpX)
	y, yat := ratio(m.SharpY)
	if x <= y {
		return blurFacts{"x", x, y, xat}
	}
	return blurFacts{"y", y, x, yat}
}

// blendLeft judges whether the frames between a and e are blends of frames a
// and e: of each frame at least blendMid of the way from both ends (by
// distance), what the best blend of the two leaves, over its distance to
// the nearer end; the median of those, and the frame whose blend is most
// even (nearest half of each). ok is false when no frame is that far from
// both ends.
func (m *Measure) blendLeft(a, e int) (float64, int, bool) {
	A, B := m.channels(m.clamp(a), false), m.channels(m.clamp(e), false)
	dist := func(x, y []float64) float64 {
		s := 0.0
		for p := range x {
			s += math.Abs(x[p] - y[p])
		}
		return s / float64(len(x))
	}
	d := dist(A, B)
	if d == 0 {
		return 0, -1, false
	}
	var left []float64
	even, evenBy := -1, math.Inf(1)
	for j := a + 1; j < e; j++ {
		X := m.channels(m.clamp(j), false)
		near := min(dist(X, A), dist(X, B))
		if near < blendMid*d {
			continue
		}
		num, den := 0.0, 0.0
		for p := range X {
			num += (X[p] - B[p]) * (A[p] - B[p])
			den += (A[p] - B[p]) * (A[p] - B[p])
		}
		al := 0.0
		if den > 0 {
			al = max(0, min(1, num/den))
		}
		r := 0.0
		for p := range X {
			r += math.Abs(X[p] - (al*A[p] + (1-al)*B[p]))
		}
		left = append(left, r/float64(len(X))/near)
		if by := math.Abs(al - 0.5); by < evenBy {
			even, evenBy = j, by
		}
	}
	if len(left) == 0 {
		return 0, -1, false
	}
	return median(left), even, true
}
