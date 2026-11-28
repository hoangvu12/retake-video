package analyze

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Camera motion per scene (ours): the camera's steps (see Step) as stretches
// of one move each.
//
// Each step (a span step, or a frame step where the scene is too short) is
// judged by region first (see regionFits), so a move is the camera's only
// when the whole frame makes it:
//   - camera: tiles along cameraEdges of the frame's four sides have detail
//     (a picture moving on a plain ground shows no camera move), none holds
//     still, and the whole frame's move carries at least wholeAgree of them,
//     or, for a slow move over fine detail whose other tiles change by
//     aliasing, carries slowAgree of them and explains cameraExplains of the
//     frame's change; a move that is mostly a change of scale (a push or
//     pull) must explain moveExplains of it, as a push or pull between
//     scenes must;
//   - layer: some tile with detail holds still while at least layerMin of
//     them move (carried by the frame's move or by a shift of their own): a
//     layer moving under a fixed overlay, or part of the frame scaling;
//   - hold: nothing moves, and every tile that changes does so by under
//     shimmer of its detail (grain, a flicker of light);
//   - unclear: the change is not motion (a fade, graphics appearing, a
//     picture changing shape, text typing on) or no move explains it.
//
// Something appearing can seem to shift a tile its own way (a line typing
// on seems to slide along): when no tile moves with the whole frame and
// every tile that seems to move was plain before (or, when only one does,
// gains appearMore times its detail), they change instead.
//
// A frame takes the judgement most of the steps within cameraSmooth seconds
// either side share. On camera frames the move is read from those steps as
// rates in % of the frame per second: pan (sideways, in % of the frame's
// width), tilt (up or down, in % of its height) and zoom (its scale, halved:
// a 20% zoom moves the frame's edges by 10% of it, as a 10% pan does). The
// camera holds while every rate is under holdRate; otherwise it makes the
// move whose rate is largest, or drifts when the next largest comes within
// driftShare of it. Stretches of one move join, and a stretch shorter than
// cameraMinRun seconds joins the longer of its neighbours.
//
// With under two tiles of detail (a plain ground with one small thing on it)
// a step holds when the picture changes under cameraStill and that thing
// neither moves nor changes, and is unclear otherwise. Steps in a dissolve,
// crossfade or change that ends the scene are left out, and so are unclear
// steps in a push or pull that ends it (a whole-frame move the transition
// measured, too fast for the tiles): a stretch of the scene with none is
// part of its neighbours' stretches, and a scene with none is one stretch,
// unclear.
//
// Where a scene change measured a move (see Scene's cam: a push, pull,
// slide or whip into the next scene, part of the frame scaling into it, or
// the move a cut sits inside, on both sides of the cut), its frames are one
// stretch making that move, with a note saying so: a pull-out for a pull, a
// pan or tilt for a slide or a whip (the way the picture goes; unclear for
// a whip too blurred to tell), a layer move for part of the frame scaling.
// Its amount is the whole frame's move over those frames; a push or pull's
// is the factor the scene table's evidence gives (see scaleOf), over the
// same span. A short stretch beside it making the same move joins it,
// except a push or pull's, which keeps its span. A move that keeps going
// past the span (see keepsGoing) is a row of that move after it, its note
// saying so, taking its frames from the rows there (see runOn). Every
// push-in or pull-out row gives one factor, its fastest-growing part's too
// when the subject grows faster than the frame. The frames of a dissolve or
// crossfade into the next scene are one stretch, unclear, saying so: no
// camera move is read through a fade.
//
// A layer stretch is judged again over its whole length (see checkLayer):
// it stays a layer only when a part truly holds and the rest travels
// layerTravel % of the frame or more; the rest scaling about the part that
// holds is a push-in or pull-out with its factor; nothing truly holding
// makes it the whole frame's move, a hold or unclear. On a hold stretch,
// the frames where text or a mark arrives (see heldChange, measured by
// Detail) are unclear.
//
// Measured on Timeless, one drift over a wall of type specimens: its pan
// runs at 4-25% of the width a second; it holds still from 8.9 to 11.7 s
// (under 2% a second; still between 9.0 and 11.6 s), while chat bubbles
// appear over 9.8-11.1 s (unclear). Its cards rise and slide under a fixed
// headline and dial: one to three tiles of the top row hold still in most
// steps, and as the cards settle (2.5-3.0 s) a slight move of the rest
// would smear the headline. Codex's lines typing on (57.2-60.2 s) seem to
// shift a plain tile or two their own way. Stampede's slow zoom over a
// globe (16.1-17.0 s) explains 17-30% of the change, its push-ins 35-65%.
const (
	cameraSmooth   = 0.2 // seconds either side
	holdRate       = 3.0 // % of the frame per second
	driftShare     = 0.7
	cameraMinRun   = 0.3 // seconds
	cameraStill    = 1.0
	cameraExplains = 0.3

	wholeAgree = 0.6
	slowAgree  = 0.3 // with none holding and the whole fit explaining
	// A camera move needs detail along this many of the frame's four sides.
	cameraEdges = 3
	layerMin    = 0.2
	// A tile seeming to move with this many times the detail it had is
	// something appearing.
	appearMore = 1.25
	// A held picture's tiles may change by this share of their detail
	// (grain, a flicker of light).
	shimmer   = 0.15
	keepStill = 0.3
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
	// MoveLayer: part of the frame moves while a large part holds still; no
	// camera move. Its Note says what holds and how the rest moves.
	MoveLayer = "layer"
	// MoveUnclear: the picture changes in ways no move explains (a fade,
	// graphics appearing or changing shape), or nothing could be read.
	MoveUnclear = "unclear"
)

// CameraMove is one stretch of a scene with one camera move, From to To
// seconds. Amount is how far it went: for a pan or tilt the picture's shift
// in % of the frame's width or height, for a push-in or pull-out its change
// of scale in % (25 is 1.25x), for a drift its shift in % of the frame's
// width, for a layer move the moving part's shift (or, when it grows or
// shrinks, its parts' travel) in % of the frame's width, for a hold or an
// unclear stretch 0 (and for a layer move taken from a scene change).
// Note says, for a layer move, which parts of the frame hold still and how
// the rest moves, for an unclear stretch why, for a stretch taken from a
// scene change's measured move that it is, and for a push-in or pull-out
// its factor ("grows 2.20×") and, when the subject scales faster than the
// frame, its fastest-scaling part's (see scaleOf). Factor is a push-in or
// pull-out's factor (2.2 grows 2.2x, 0.75 shrinks to 0.75x), 0 for any
// other move; Amount is kept with it for older readers.
type CameraMove struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Move   string  `json:"move"`
	Amount float64 `json:"amount"`
	Factor float64 `json:"factor,omitempty"`
	Note   string  `json:"note,omitempty"`
}

// Size is how far the move went, as the tables print it: a push-in or
// pull-out's factor ("2.20×", "0.75×"), any other move's amount ("12.3").
func (c CameraMove) Size() string {
	if c.Factor > 0 {
		return fmt.Sprintf("%.2f×", c.Factor)
	}
	if c.Move == MoveUnclear || c.Move == MoveHold {
		return fmt.Sprintf("%.1f", c.Amount)
	}
	return fmt.Sprintf("%.1f %% of the %s", c.Amount, c.Axis())
}

// Axis is the frame's side a move's amount is measured on: the height for a
// tilt or a layer whose note says a part moves up or down, else the width.
func (c CameraMove) Axis() string {
	if c.Move == MoveTiltUp || c.Move == MoveTiltDown ||
		c.Move == MoveLayer && (strings.Contains(c.Note, "moves up") || strings.Contains(c.Note, "moves down")) {
		return "height"
	}
	return "width"
}

// Step judgements, see the comment at the top.
const (
	judgeNone = iota
	judgeHold
	judgeCamera
	judgeLayer
	judgeUnclear
)

// stepJudgement is one step's reading: its judgement, its whole-frame rates,
// and which tiles hold still and the shifts of those that move (px over the
// step, as Step's).
type stepJudgement struct {
	judge  int
	rates  [3]float64
	still  [tilesX * tilesY]bool
	flat   [tilesX * tilesY]bool
	moving [tilesX * tilesY]bool
	sx, sy [tilesX * tilesY]float64
}

// Camera lists the camera's moves over scenes[i], end to end (kept in
// derived.json: see memo).
func (m *Measure) Camera(scenes []Scene, i int) []CameraMove {
	var out []CameraMove
	m.memo("camera", fmt.Sprint(i, scenesKey(scenes)), &out, func() { out = m.camera(scenes, i) })
	return out
}

func (m *Measure) camera(scenes []Scene, i int) []CameraMove {
	s := scenes[i]
	fps := m.FPS
	a := m.clamp(int(math.Round(s.Start * fps)))
	e := min(m.Frames, int(math.Round(s.End*fps)))
	// The moves the scene changes measured over this scene's frames: the
	// one a cut into this scene sits inside, running on, and the one into
	// the next scene. Their rows are those moves.
	var forced []camSpan
	if c := s.cam; c.move != "" && c.e > a {
		c.a, c.e = a, min(c.e, e)
		forced = append(forced, c)
	}
	// The next scene's change, when it is a fade or a change no move
	// explains, is no camera move: leave its frames out.
	// When it is a move the transition has already measured, a step running
	// into it too fast for the tiles to read is no evidence against it:
	// such steps count for nothing.
	fade, zoom := e, e
	if i+1 < len(scenes) {
		next := scenes[i+1]
		switch next.Kind {
		case KindDissolve, KindCrossfade, KindChange:
			fade = max(a, min(e, next.first))
		}
		// A dissolve or crossfade is its own row: no camera move is read
		// through it.
		if (next.Kind == KindDissolve || next.Kind == KindCrossfade) && fade < e && (len(forced) == 0 || forced[0].e <= fade) {
			forced = append(forced, camSpan{move: MoveUnclear, a: fade, e: e, skip: -1,
				note: fmt.Sprintf("the %s into the next scene from %s s: no camera move is read through it", next.Kind, m.secs(fade))})
		}
		if c := next.cam; c.move != "" && c.a < e {
			c.a, c.e = max(a, c.a), min(c.e, e)
			if len(forced) > 0 {
				c.a = max(c.a, forced[0].e)
			}
			if c.a < c.e {
				forced = append(forced, c)
			}
			if next.Kind == KindPush || next.Kind == KindPull {
				zoom = c.a
			}
		}
	}
	// A move a scene change measured that runs on past its span (see
	// keepsGoing) is a row of that move as far as it goes: the move into
	// this scene past the scene's start, the move a cut sits inside past
	// its end. It takes its frames from the rows after the span once they
	// are judged (see runOn).
	var goes *camSpan
	if c := s.cam; c.move != "" && c.move != MoveLayer && c.move != MoveUnclear && e > a {
		start := a
		if c.e > a {
			start = min(c.e, e)
		}
		limit := min(e, fade)
		for _, f := range forced {
			if f.a >= start {
				limit = min(limit, f.a)
			}
		}
		if end, travel := m.keepsGoing(start, limit, c.move); end > start {
			what := fmt.Sprintf("the %s into this scene", s.Kind)
			if s.Kind == KindCut {
				what = fmt.Sprintf("the move the cut at %s s sits inside", m.secs(a))
			}
			goes = &camSpan{move: c.move, a: start, e: end, skip: -1, amount: travel,
				note: fmt.Sprintf("%s keeps going past %s s, where the scene table's span ends", what, m.secs(start))}
		}
	}
	if e <= a {
		return []CameraMove{}
	}
	w := int(math.Round(cameraSmooth * fps))
	// The span steps that lie in the scene; frame steps where it is too
	// short.
	per, from, lo, hi := m.spanFrames(), m.Spans, a, e-1-m.spanFrames()
	if hi < lo {
		per, from, lo, hi = 1, m.Motion, a, min(e-2, len(m.Motion)-1)
	}
	luma := map[int][]float64{}
	lumaOf := func(f int) []float64 {
		if v, ok := luma[f]; ok {
			return v
		}
		luma[f] = m.channels(m.clamp(f), true)
		return luma[f]
	}
	judged := make([]stepJudgement, max(0, hi-lo+1))
	for j := lo; j <= hi; j++ {
		if j+per <= fade && j < len(from) {
			judged[j-lo] = m.judgeStep(from[j], lumaOf(j), lumaOf(j+per), per)
			if j+per > zoom && judged[j-lo].judge == judgeUnclear {
				judged[j-lo].judge = judgeNone
			}
		}
	}

	labels := make([]string, e-a)
	rates := make([][3]float64, e-a)
	for f := range labels {
		k := a + f
		// The steps that start within cameraSmooth of k; the nearest when
		// none does.
		jlo, jhi := max(lo, k-w), min(hi, k+w-per)
		if jhi < jlo && hi >= lo {
			jlo = max(lo, min(hi, k))
			jhi = jlo
		}
		var count [5]int
		for j := jlo; j <= jhi; j++ {
			count[judged[j-lo].judge]++
		}
		best := judgeNone
		for _, jd := range []int{judgeHold, judgeCamera, judgeLayer, judgeUnclear} {
			if count[jd] > 0 && count[jd] > count[best] || best == judgeNone && count[jd] > 0 {
				best = jd
			}
		}
		if best == judgeNone {
			continue
		}
		var r [3]float64
		n := 0.0
		for j := jlo; j <= jhi; j++ {
			if sj := judged[j-lo]; sj.judge == best {
				n++
				for c := range r {
					r[c] += sj.rates[c]
				}
			}
		}
		for c := range r {
			r[c] /= n
		}
		rates[f] = r
		switch best {
		case judgeHold:
			labels[f] = MoveHold
		case judgeCamera:
			labels[f] = moveOf(r[0], r[1], r[2])
		case judgeLayer:
			labels[f] = MoveLayer
		case judgeUnclear:
			labels[f] = MoveUnclear
		}
	}

	// Runs of one label between the measured moves, short ones joined to
	// the longer neighbour; then the measured moves' own runs.
	minRun := int(math.Round(cameraMinRun * fps))
	var runs []camRun
	pos, before := 0, ""
	// A push or pull a scene change measured keeps its own span: a stretch
	// beside it making the same move doesn't join it (the scene table's
	// span and factor are the row's).
	own := func(c *camSpan) string {
		if scaleMove(c.move) {
			return ""
		}
		return c.move
	}
	for k := range forced {
		c := &forced[k]
		runs = append(runs, labelRuns(labels, pos, c.a-a, minRun, before, own(c))...)
		runs = append(runs, camRun{lo: c.a - a, hi: c.e - a, move: c.move, span: c})
		pos, before = c.e-a, own(c)
	}
	runs = append(runs, labelRuns(labels, pos, e-a, minRun, before, "")...)
	// A camera move under a part that keeps holding still is a layer move.
	for i, r := range runs {
		if r.span == nil && slices.Contains(cameraMoves, r.move) && keepsStill(judged, lo, hi, a+r.lo-w, a+r.hi+w-per) {
			runs[i].move = MoveLayer
		}
	}
	// A layer row stands only when one part truly holds and the rest truly
	// moves over its whole stretch.
	var ends []int
	for _, r := range runs {
		if r.span == nil && r.move == MoveLayer {
			ends = append(ends, a+r.lo, min(m.Frames-1, a+r.hi))
		}
	}
	m.prefetch(ends)
	for i, r := range runs {
		if r.span == nil && r.move == MoveLayer {
			_, note, held := layerOf(judged, lo, hi, a+r.lo-w, a+r.hi+w-per, per)
			c := m.checkLayer(a+r.lo, min(m.Frames-1, a+r.hi), held, note)
			runs[i].move, runs[i].check, runs[i].checkLo, runs[i].checkHi = c.move, &c, r.lo, r.hi
		}
	}
	// A held picture that changes where the tiles can't see (small text
	// typing on) is unclear over that part.
	for i := 0; i < len(runs); i++ {
		r := runs[i]
		if r.span != nil || r.move != MoveHold {
			continue
		}
		from, to, ok := m.heldChange(a+r.lo, min(m.Frames, a+r.hi))
		if !ok {
			continue
		}
		from, to = from-a, to-a
		if from-r.lo < minRun {
			from = r.lo
		}
		if r.hi-to < minRun {
			to = r.hi
		}
		note := &runCheck{MoveUnclear, 0, "something appears or changes on a held picture (text typing on, a mark drawing on): no camera move", nil}
		var parts []camRun
		if from > r.lo {
			parts = append(parts, camRun{lo: r.lo, hi: from, move: MoveHold, check: r.check, checkLo: r.lo, checkHi: from})
		}
		parts = append(parts, camRun{lo: from, hi: to, move: MoveUnclear, check: note, checkLo: from, checkHi: to})
		if to < r.hi {
			parts = append(parts, camRun{lo: to, hi: r.hi, move: MoveHold, check: r.check, checkLo: to, checkHi: r.hi})
		}
		runs = slices.Replace(runs, i, i+1, parts...)
		i += len(parts) - 1
	}
	if goes != nil {
		runs = runOn(runs, goes, a, minRun)
	}
	runs = joinRuns(runs, minRun)
	out := make([]CameraMove, len(runs))
	for i, r := range runs {
		// How far: the rates over its frames, each 1/fps seconds.
		var pan, tilt, zoom float64
		for i := r.lo; i < r.hi; i++ {
			pan += rates[i][0] / fps
			tilt += rates[i][1] / fps
			zoom += rates[i][2] / fps
		}
		amount, note := 0.0, ""
		switch {
		case r.check != nil:
			amount, note = r.check.amount, r.check.note
			if (r.lo != r.checkLo || r.hi != r.checkHi) && slices.Contains(cameraMoves, r.move) {
				// Joined to a row of the same move: the whole frame's move over both.
				var all [tilesX * tilesY]bool
				for t := range all {
					all[t] = true
				}
				_, amount = wholeMove(m.partFit(a+r.lo, min(m.Frames-1, a+r.hi), boxesOf(all)).total)
			}
		case r.span != nil:
			// A measured move: how far the picture goes over its frames.
			note = r.span.note
			switch {
			case r.span.amount > 0 && r.lo == r.span.a-a && r.hi == r.span.e-a:
				amount = r.span.amount
			case r.move != MoveLayer && r.move != MoveUnclear:
				amount = m.motionOf(a+r.lo, a+r.hi, r.span.skip).amount(r.move)
			}
		case r.move == MovePanLeft, r.move == MovePanRight:
			amount = math.Abs(pan)
		case r.move == MoveTiltUp, r.move == MoveTiltDown:
			amount = math.Abs(tilt)
		case r.move == MovePushIn, r.move == MovePullOut:
			amount = (math.Exp(math.Abs(zoom)*2/100) - 1) * 100
		case r.move == MoveDrift:
			amount = math.Hypot(pan, tilt)
		case r.move == MoveLayer:
			amount, note, _ = layerOf(judged, lo, hi, a+r.lo-w, a+r.hi+w-per, per)
		case r.move == MoveUnclear:
			note = "the picture changes in ways no move explains: a fade, graphics appearing, or things changing shape"
		case r.move == "":
			r.move = MoveUnclear
			note = "no step of the camera could be read here"
		}
		factor := 0.0
		if scaleMove(r.move) {
			factor, amount, note = m.scaleRow(a+r.lo, a+r.hi, r, amount, note)
		}
		out[i] = CameraMove{From: sec3(float64(a+r.lo) / fps), To: sec3(float64(a+r.hi) / fps), Move: r.move,
			Amount: math.Round(amount*10) / 10, Factor: math.Round(factor*100) / 100, Note: note}
	}
	out[0].From = sec3(s.Start)
	out[len(out)-1].To = sec3(s.End)
	return out
}

// runOn gives g, a move running on past the span a scene change measured
// (frames from the scene's first, a), a run of its own over its frames,
// taken from the runs there, which were judged over their whole stretch
// and keep that judgement over what is left of them; what is left under
// minRun frames joins the run after it (or g's when there is none to join).
// A run there already making g's move stays as it is.
func runOn(runs []camRun, g *camSpan, a, minRun int) []camRun {
	lo, hi := g.a-a, g.e-a
	i := slices.IndexFunc(runs, func(r camRun) bool { return r.hi > lo })
	if i < 0 || runs[i].move == g.move {
		return runs
	}
	var out []camRun
	out = append(out, runs[:i]...)
	if r := runs[i]; r.lo < lo {
		r.hi = lo
		out = append(out, r)
	}
	gr := camRun{lo: lo, hi: hi, move: g.move, span: g}
	j := i
	for j < len(runs) && runs[j].lo < hi && runs[j].span == nil {
		j++
	}
	var rest []camRun
	if j > i && runs[j-1].hi > hi {
		r := runs[j-1]
		r.lo = hi
		rest = append(rest, r)
	}
	if len(rest) > 0 && rest[0].hi-rest[0].lo < minRun {
		if j < len(runs) && runs[j].span == nil {
			runs[j].lo = rest[0].lo
		} else {
			gr.hi = rest[0].hi
		}
		rest = nil
	}
	out = append(out, gr)
	out = append(out, rest...)
	return append(out, runs[j:]...)
}

// scaleRow is a push-in or pull-out row's factor over analysis frames [lo,
// hi), its amount and note (amount and note as worked out so far): the
// scene table's factor for a push or pull it measured (its note already
// says it), the factor of a layer row judged a push or pull on the part
// that holds (see checkLayer) over the stretch it was judged on, else the
// chain of fine fits (see scaleOf) of the part that scales or of the whole
// frame; and, when the subject grows faster than the frame, its
// fastest-growing part. A fit that goes the other way keeps the steps'
// amount. Measured on Codex: its phone grows 1.85x at 3.8-4.7 s and
// shrinks to 0.76x at 51.7-52.7 s by the part's fit (by eye 1.85x and
// 0.78x), 1.89x and 0.89x by the chain.
func (m *Measure) scaleRow(lo, hi int, r camRun, amount float64, note string) (float64, float64, string) {
	var boxes []box
	skip := -1
	if r.span != nil {
		skip = r.span.skip
	}
	if r.check != nil && r.check.scaled != nil {
		boxes = r.check.scaled
	}
	f, part := m.scaleOf(lo, hi, skip, boxes)
	if r.span != nil && r.span.factor > 0 {
		return r.span.factor, scaleAmount(r.span.factor), note + partWords(f, part)
	}
	if r.check != nil && r.check.scaled != nil && r.lo == r.checkLo && r.hi == r.checkHi {
		// The part's own fit over the stretch it was judged on (see
		// checkLayer) holds its factor better than a chain of slight steps.
		f = 1 + r.check.amount/100
		if r.move == MovePullOut {
			f = 1 / f
		}
	}
	if (f > 1) != (r.move == MovePushIn) || math.Abs(math.Log(f)) < settleScale {
		f = 1 + amount/100
		if r.move == MovePullOut {
			f = 1 / f
		}
		part = f
	}
	switch {
	case r.check != nil && r.check.scaled != nil:
		note = fmt.Sprintf("%s: the rest %s, a %s on it", r.check.note, scaleWords(f), r.move)
	case note == "":
		note = "the frame " + scaleWords(f) + ", by its fit from frame to frame"
	default:
		note += ": the frame " + scaleWords(f)
	}
	return f, scaleAmount(f), note + partWords(f, part)
}

// camRun is a stretch of a scene's frames [lo, hi) (from its start) with
// one camera move; span is the scene change's measured move it is, if any.
type camRun struct {
	lo, hi int
	move   string
	span   *camSpan
	// check is the layer row it was, judged again (see checkLayer); lo and
	// hi its frames then.
	check            *runCheck
	checkLo, checkHi int
}

// labelRuns are the runs of one label over labels[from:to], short ones
// (under minRun frames) joined to the longer neighbour, stretches with no
// label first; a short run at either end making the move of the measured
// move beside it (before, after) stays, to join it.
func labelRuns(labels []string, from, to, minRun int, before, after string) []camRun {
	var runs []camRun
	for i := from; i < to; i++ {
		if l := labels[i]; len(runs) > 0 && runs[len(runs)-1].move == l {
			runs[len(runs)-1].hi = i + 1
		} else {
			runs = append(runs, camRun{lo: i, hi: i + 1, move: l})
		}
	}
	for len(runs) > 1 {
		k := slices.IndexFunc(runs, func(r camRun) bool { return r.move == "" })
		for i, r := range runs {
			if i == 0 && r.move != "" && r.move == before || i == len(runs)-1 && r.move != "" && r.move == after {
				continue
			}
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
		runs = joinRuns(runs, 0)
	}
	return runs
}

// apartNotes says whether runs x and y, of one move, say different things:
// one a scene change's measured move (a dissolve), the other judged again,
// two different measured moves (a slide and its running on), or either a
// measured push or pull (it keeps its own span) and the other not that one.
func apartNotes(x, y camRun) bool {
	return x.span != nil && y.check != nil || x.check != nil && y.span != nil ||
		x.span != y.span && (scaleSpan(x) || scaleSpan(y) || x.span != nil && y.span != nil)
}

// scaleMove says whether move is a push-in or pull-out.
func scaleMove(move string) bool { return move == MovePushIn || move == MovePullOut }

// scaleSpan says whether r is a push or pull a scene change measured.
func scaleSpan(r camRun) bool { return r.span != nil && scaleMove(r.span.move) }

// joinRuns joins neighbouring runs of one move (unless apartNotes), and joins a run of no
// measured move, under minRun frames, that is all there is between measured
// moves (or a measured move and the scene's edge) to the measured move
// beside it (not to a push or pull, which keeps its span, when the other
// side has a move to join).
func joinRuns(runs []camRun, minRun int) []camRun {
	for i := 0; i < len(runs); i++ {
		r := runs[i]
		short := len(runs) > 1 && r.span == nil && r.hi-r.lo < minRun &&
			(i == 0 || runs[i-1].span != nil) && (i+1 == len(runs) || runs[i+1].span != nil)
		if short && i > 0 && scaleSpan(runs[i-1]) && i+1 < len(runs) && !scaleSpan(runs[i+1]) {
			// Into the move after it instead.
			runs[i+1].lo = r.lo
			runs = slices.Delete(runs, i, i+1)
			i--
			continue
		}
		short = short && !(i > 0 && scaleSpan(runs[i-1]) || i == 0 && i+1 < len(runs) && scaleSpan(runs[i+1]))
		switch {
		case i > 0 && (runs[i-1].move == r.move && !apartNotes(runs[i-1], r) || short):
			runs[i-1].hi = r.hi
			if runs[i-1].check == nil && r.check != nil {
				runs[i-1].check, runs[i-1].checkLo, runs[i-1].checkHi = r.check, r.checkLo, r.checkHi
			}
			if r.span != nil {
				runs[i-1].span, runs[i-1].move = r.span, r.move
			}
		case short:
			runs[i+1].lo = r.lo
		default:
			continue
		}
		runs = slices.Delete(runs, i, i+1)
		i--
	}
	return runs
}

// judgeStep judges the step st from luma frame fa to fb, n frames on (see
// the comment at the top).
func (m *Measure) judgeStep(st Step, fa, fb []float64, n int) stepJudgement {
	fps := m.FPS
	// A step's shift is where the later frame's pixel was: a shift to the
	// right is the picture moving left, the camera panning right.
	out := stepJudgement{judge: judgeUnclear, rates: [3]float64{st.X / float64(n) / rgbW * 100 * fps,
		st.Y / float64(n) / rgbH * 100 * fps, -math.Log(st.S) / float64(n) * 100 * fps / 2}}
	fits := regionFits(fa, fb, st.xform())
	c := tileCounts(fits)
	textured := len(fits) - c[tileFlat]
	// Something appearing (text typing on, graphics drawing on) can seem to
	// move a tile its own way. When nothing moves with the whole frame and
	// every tile that seems to move was plain before (or, when only one
	// does, has appearMore times the detail it had), it is no move.
	if c[tileCarried] == 0 && c[tileMoving] > 0 {
		appear := 0
		for i, f := range fits {
			x0, y0 := (i%tilesX)*tileW, (i/tilesX)*tileH
			if ta, tb := texture(fa, x0, y0), texture(fb, x0, y0); f.kind == tileMoving && (ta < tileTexture || c[tileMoving] == 1 && tb >= appearMore*ta) {
				appear++
			}
		}
		if appear == c[tileMoving] {
			for i, f := range fits {
				if f.kind == tileMoving {
					fits[i].kind = tileChanged
				}
			}
			c[tileChanged] += appear
			c[tileMoving] = 0
		}
	}
	if textured < 2 {
		// A plain ground with one small thing on it holds only when that
		// thing does (not a title fading in or growing).
		if warpDist(fa, fb, xform{1, 0, 0}, 1, 0) < cameraStill && c[tileChanged]+c[tileMoving] == 0 {
			out.judge = judgeHold
		}
		return out
	}
	T := float64(textured)
	moving := c[tileCarried] + c[tileMoving]
	for i, f := range fits {
		out.still[i] = f.kind == tileStillK
		out.flat[i] = f.kind == tileFlat
		if f.kind == tileCarried || f.kind == tileMoving {
			out.moving[i] = true
			out.sx[i], out.sy[i] = f.sx, f.sy
		}
	}
	explains := func(share float64) bool { return st.D <= (1-share)*warpDist(fa, fb, xform{1, 0, 0}, 1, 0) }
	// A push or pull: the whole frame's move is mostly a change of scale.
	zooms := math.Abs(out.rates[2]) > max(math.Abs(out.rates[0]), math.Abs(out.rates[1]))
	switch {
	case moving == 0 && m.shimmers(fits, fa, fb):
		out.judge = judgeHold
	case moving == 0:
		// Something appears or changes on a frame that otherwise holds.
	case c[tileStillK] > 0 && float64(moving) >= max(1, layerMin*T):
		out.judge = judgeLayer
	case edgesWithDetail(fits) < cameraEdges:
		// The frame's edges show no move: a picture moving on a plain
		// ground.
	case zooms && !explains(moveExplains):
		// A change of scale too slight for the tiles to show, explaining
		// little of the change: no push or pull.
	case c[tileStillK] == 0 && float64(c[tileCarried]) >= wholeAgree*T:
		out.judge = judgeCamera
	case c[tileStillK] == 0 && float64(c[tileCarried]) >= slowAgree*T && explains(cameraExplains):
		// A slow move over fine detail: the tiles it does not carry
		// change by aliasing or seem to shift their own way, none holds
		// still, and the whole frame's move explains the change.
		out.judge = judgeCamera
	}
	return out
}

// shimmers says whether every tile of fits that changes (from luma frame
// fa to fb) changes by under shimmer of its detail: grain or a flicker on a
// held picture, not something appearing, fading or changing shape.
func (m *Measure) shimmers(fits [tilesX * tilesY]tileFit, fa, fb []float64) bool {
	for i, f := range fits {
		if f.kind != tileChanged {
			continue
		}
		x0, y0 := (i%tilesX)*tileW, (i/tilesX)*tileH
		if tileDist(fa, fb, xform{1, 0, 0}, x0, y0) >= shimmer*max(texture(fa, x0, y0), texture(fb, x0, y0)) {
			return false
		}
	}
	return true
}

// edgesWithDetail counts the frame's sides (left, right, top, bottom) with a
// tile of detail along them.
func edgesWithDetail(fits [tilesX * tilesY]tileFit) int {
	var side [4]bool
	for i, f := range fits {
		if f.kind == tileFlat {
			continue
		}
		x, y := i%tilesX, i/tilesX
		side[0] = side[0] || x == 0
		side[1] = side[1] || x == tilesX-1
		side[2] = side[2] || y == 0
		side[3] = side[3] || y == tilesY-1
	}
	n := 0
	for _, s := range side {
		if s {
			n++
		}
	}
	return n
}

// cameraMoves are the moves that say the whole frame moved.
var cameraMoves = []string{MovePanLeft, MovePanRight, MoveTiltUp, MoveTiltDown, MovePushIn, MovePullOut, MoveDrift}

// keepsStill says whether, over the steps starting in [from, to] that move
// (camera or layer steps), some tile holds still in keepStill or more of
// those where it has detail, and in two steps at least: a fixed part the
// camera would have moved.
func keepsStill(judged []stepJudgement, lo, hi, from, to int) bool {
	var still, seen [tilesX * tilesY]int
	for j := max(lo, from); j <= min(hi, to); j++ {
		sj := judged[j-lo]
		if sj.judge != judgeCamera && sj.judge != judgeLayer {
			continue
		}
		for t := range sj.still {
			if !sj.flat[t] {
				seen[t]++
			}
			if sj.still[t] {
				still[t]++
			}
		}
	}
	for t := range still {
		if still[t] >= 2 && float64(still[t]) >= keepStill*float64(seen[t]) {
			return true
		}
	}
	return false
}

// layerOf describes the layer move from the layer steps starting in [from,
// to] (judged[j-lo] is the step from frame j, per frames long): the
// tiles holding still in most of them, how the rest moves (see layerWay),
// and how far, in % of the frame's width.
func layerOf(judged []stepJudgement, lo, hi, from, to, per int) (float64, string, [tilesX * tilesY]bool) {
	var still, moved [tilesX * tilesY]int
	var sx, sy [tilesX * tilesY]float64
	n := 0
	for j := max(lo, from); j <= min(hi, to); j++ {
		sj := judged[j-lo]
		if sj.judge != judgeLayer && sj.judge != judgeCamera {
			continue
		}
		n++
		for t := range sj.still {
			if sj.still[t] {
				still[t]++
			}
			if sj.moving[t] {
				moved[t]++
				// A span step overlaps the next per-1: count each frame once.
				sx[t] += sj.sx[t] / float64(per)
				sy[t] += sj.sy[t] / float64(per)
			}
		}
	}
	var held [tilesX * tilesY]bool
	if n == 0 {
		return 0, "part of the frame moves while the rest holds still", held
	}
	var holds, moves []int
	var mx, my []float64
	for t := range still {
		switch {
		case 2*still[t] >= n:
			holds = append(holds, t)
		case 2*moved[t] >= n:
			moves = append(moves, t)
			mx = append(mx, sx[t])
			my = append(my, sy[t])
		}
	}
	if len(holds) == 0 {
		// No tile holds in most steps: name those that hold most often.
		best := slices.Max(still[:])
		for t := range still {
			if still[t] == best {
				holds = append(holds, t)
			}
		}
	}
	way := layerWay(moves, mx, my)
	// How far: the moving tiles' mean shift, or their mean travel when they
	// grow or shrink.
	var tx, ty, path float64
	for k := range moves {
		tx += mx[k]
		ty += my[k]
		path += math.Hypot(mx[k], my[k])
	}
	// How far, in % of the frame: a move one way on each axis's own length
	// (up or down in % of the height, as the row says: see Size), a spread
	// along its path in % of the width.
	amount := 0.0
	if k := float64(len(moves)); k > 0 {
		amount = math.Hypot(tx/k/rgbW, ty/k/rgbH) * rgbW
		if !strings.HasPrefix(way, "moves") {
			amount = path / k
		}
	}
	for _, t := range holds {
		held[t] = true
	}
	names, verb := regionNames(holds), "holds"
	if strings.Contains(names, ",") {
		verb = "hold"
	}
	return amount / rgbW * 100, fmt.Sprintf("the %s %s still while the rest %s", names, verb, way), held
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
