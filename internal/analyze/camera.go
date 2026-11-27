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
//     frame's change;
//   - layer: some tile with detail holds still while at least layerMin of
//     them move (carried by the frame's move or by a shift of their own): a
//     layer moving under a fixed overlay, or part of the frame scaling;
//   - hold: nothing moves, and at most changeMost of the tiles change;
//   - unclear: the change is not motion (a fade, graphics appearing, a
//     picture changing shape) or no move explains it.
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
// a step holds when the picture changes under cameraStill and is unclear
// otherwise. Steps in a dissolve, crossfade or change that ends the scene
// are left out, and so are unclear steps in a push or pull that ends it (a
// whole-frame move the transition measured, too fast for the tiles): a
// stretch of the scene with none is part of its neighbours' stretches, and a
// scene with none is one stretch, unclear.
//
// Measured on Timeless, one drift over a wall of type specimens: its pan
// runs at 4-25% of the width a second; it holds still from 8.9 to 11.7 s
// (under 2% a second; still between 9.0 and 11.6 s). Its cards rise and
// slide under a fixed headline and dial: one to three tiles of the top row
// hold still in most steps.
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
	changeMost  = 0.4
	keepStill   = 0.3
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
// unclear stretch 0. Note says, for a layer move, which parts of the frame
// hold still and how the rest moves, and for an unclear stretch why.
type CameraMove struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Move   string  `json:"move"`
	Amount float64 `json:"amount"`
	Note   string  `json:"note,omitempty"`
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

// Camera lists the camera's moves over scenes[i], end to end.
func (m *Measure) Camera(scenes []Scene, i int) []CameraMove {
	s := scenes[i]
	fps := m.FPS
	a := m.clamp(int(math.Round(s.Start * fps)))
	e := min(m.Frames, int(math.Round(s.End*fps)))
	// The next scene's change, when it is a fade or a change no move
	// explains, is no camera move: leave its frames out.
	// When it is a push or a pull, a whole-frame move the transition has
	// already measured, a step there too fast for the tiles to read is no
	// evidence against it: such steps count for nothing.
	fade, zoom := e, e
	if i+1 < len(scenes) {
		switch next := scenes[i+1]; next.Kind {
		case KindDissolve, KindCrossfade, KindChange:
			fade = max(a, min(e, next.first))
		case KindPush, KindPull:
			zoom = max(a, min(e, next.first))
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
		// Stretches with no step to read go first, whatever their length;
		// then the shortest.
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
	// A camera move under a part that keeps holding still is a layer move.
	for i, r := range runs {
		if slices.Contains(cameraMoves, r.move) && keepsStill(judged, lo, hi, a+r.lo-w, a+r.hi+w-per) {
			runs[i].move = MoveLayer
		}
	}
	for i := 1; i < len(runs); i++ {
		if runs[i].move == runs[i-1].move {
			runs[i-1].hi = runs[i].hi
			runs = slices.Delete(runs, i, i+1)
			i--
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
		amount, note := 0.0, ""
		switch r.move {
		case MovePanLeft, MovePanRight:
			amount = math.Abs(pan)
		case MoveTiltUp, MoveTiltDown:
			amount = math.Abs(tilt)
		case MovePushIn, MovePullOut:
			amount = (math.Exp(math.Abs(zoom)*2/100) - 1) * 100
		case MoveDrift:
			amount = math.Hypot(pan, tilt)
		case MoveLayer:
			amount, note = layerOf(judged, lo, hi, a+r.lo-w, a+r.hi+w-per, per)
		case MoveUnclear:
			note = "the picture changes in ways no move explains: a fade, graphics appearing, or things changing shape"
		case "":
			r.move = MoveUnclear
			note = "no step of the camera could be read here"
		}
		out[i] = CameraMove{From: sec3(float64(a+r.lo) / fps), To: sec3(float64(a+r.hi) / fps), Move: r.move, Amount: math.Round(amount*10) / 10, Note: note}
	}
	out[0].From = sec3(s.Start)
	out[len(out)-1].To = sec3(s.End)
	return out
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
	if textured < 2 {
		if warpDist(fa, fb, xform{1, 0, 0}, 1, 0) < cameraStill {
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
	switch {
	case moving == 0 && float64(c[tileChanged]) <= changeMost*T:
		out.judge = judgeHold
	case c[tileStillK] > 0 && float64(moving) >= max(1, layerMin*T):
		out.judge = judgeLayer
	case edgesWithDetail(fits) < cameraEdges:
		// The frame's edges show no move: a picture moving on a plain
		// ground.
	case c[tileStillK] == 0 && float64(c[tileCarried]) >= wholeAgree*T:
		out.judge = judgeCamera
	case c[tileStillK] == 0 && float64(c[tileCarried]) >= slowAgree*T &&
		st.D <= (1-cameraExplains)*warpDist(fa, fb, xform{1, 0, 0}, 1, 0):
		// A slow move over fine detail: the tiles it does not carry
		// change by aliasing or seem to shift their own way, none holds
		// still, and the whole frame's move explains the change.
		out.judge = judgeCamera
	}
	return out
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
func layerOf(judged []stepJudgement, lo, hi, from, to, per int) (float64, string) {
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
	if n == 0 {
		return 0, "part of the frame moves while the rest holds still"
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
	amount := 0.0
	if k := float64(len(moves)); k > 0 {
		amount = math.Hypot(tx/k, ty/k)
		if !strings.HasPrefix(way, "moves") {
			amount = path / k
		}
	}
	names, verb := regionNames(holds), "holds"
	if strings.Contains(names, ",") {
		verb = "hold"
	}
	return amount / rgbW * 100, fmt.Sprintf("the %s %s still while the rest %s", names, verb, way)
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
