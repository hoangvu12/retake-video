package analyze

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/hoangvu12/retake-video/internal/ff"
)

// Fine fits of part of the frame (ours), at fineW x fineH luma, to tell a
// layer move from a camera move, a drift or a hold by how far each part
// travels over a whole stretch (see checkLayer).
const fineW, fineH = 80, 45

// halve is a grayW x grayH luma frame at fineW x fineH, by 2x2 means.
func halve(g []byte) []byte {
	out := make([]byte, fineBytes)
	for y := range fineH {
		for x := range fineW {
			p := 2*y*grayW + 2*x
			out[y*fineW+x] = byte((int(g[p]) + int(g[p+1]) + int(g[p+grayW]) + int(g[p+grayW+1]) + 2) / 4)
		}
	}
	return out
}

// fineFrame is analysis frame i at fineW x fineH luma, as floats.
func (m *Measure) fineFrame(i int) []float64 {
	i = m.clamp(i)
	px := m.fine[i*fineBytes : (i+1)*fineBytes]
	out := make([]float64, fineBytes)
	for p, v := range px {
		out[p] = float64(v)
	}
	return out
}

// box is a rectangle of a fineW x fineH frame.
type box struct{ x0, y0, w, h int }

// fineTile is the box of the 4x3 grid's tile i at fineW x fineH.
func fineTile(i int) box {
	tx, ty := i%tilesX, i/tilesX
	x0, x1 := tx*fineW/tilesX, (tx+1)*fineW/tilesX
	y0, y1 := ty*fineH/tilesY, (ty+1)*fineH/tilesY
	return box{x0, y0, x1 - x0, y1 - y0}
}

// boxesOf are the tiles in mask, as boxes.
func boxesOf(mask [tilesX * tilesY]bool) []box {
	var out []box
	for i, on := range mask {
		if on {
			out = append(out, fineTile(i))
		}
	}
	return out
}

// fineDist is the mean |b(p) - a(t(p))| over the pixels of b's boxes that t
// keeps inside a (bilinear; t in fine px, about the frame's centre), +Inf
// when under half of them.
func fineDist(a, b []float64, t xform, boxes []box) float64 {
	return fineDistStep(a, b, t, boxes, 1)
}

// fineDistStep is fineDist over every step-th pixel each way.
func fineDistStep(a, b []float64, t xform, boxes []box, step int) float64 {
	const w, h = fineW, fineH
	sum, n, all := 0.0, 0, 0
	for _, bx := range boxes {
		all += ((bx.w + step - 1) / step) * ((bx.h + step - 1) / step)
		for y := bx.y0; y < bx.y0+bx.h; y += step {
			ay := (float64(y)+0.5-h/2.0)*t.s + h/2.0 + t.dy - 0.5
			if ay < 0 || ay > h-1 {
				continue
			}
			yy := int(ay)
			y1, fy := min(yy+1, h-1), ay-float64(yy)
			for x := bx.x0; x < bx.x0+bx.w; x += step {
				ax := (float64(x)+0.5-w/2.0)*t.s + w/2.0 + t.dx - 0.5
				if ax < 0 || ax > w-1 {
					continue
				}
				xx := int(ax)
				x1, fx := min(xx+1, w-1), ax-float64(xx)
				v := (a[yy*w+xx]*(1-fx)+a[yy*w+x1]*fx)*(1-fy) + (a[y1*w+xx]*(1-fx)+a[y1*w+x1]*fx)*fy
				sum += math.Abs(b[y*w+x] - v)
				n++
			}
		}
	}
	if all == 0 || n*2 < all {
		return math.Inf(1)
	}
	return sum / float64(n)
}

// fineSearch finds the scale and shift near c that best carry a onto b's
// boxes: scale within c.s*(1±rs), shift within ±reach fine px, then finer
// around the best, down to a tenth of a pixel.
func fineSearch(a, b []float64, boxes []box, c xform, rs, reach float64) (xform, float64) {
	var best float64
	bt := c
	// sub: the pixel stride of a pass (the first, widest, reads every
	// other pixel each way).
	try := func(c xform, rs, r, step float64, ns, sub int) {
		best = math.Inf(1)
		for ks := -ns; ks <= ns; ks++ {
			if rs == 0 && ks != 0 {
				continue
			}
			s := c.s * (1 + rs*float64(ks)/float64(max(1, ns)))
			for dx := c.dx - r; dx <= c.dx+r+1e-9; dx += step {
				for dy := c.dy - r; dy <= c.dy+r+1e-9; dy += step {
					t := xform{s, dx, dy}
					if d := fineDistStep(a, b, t, boxes, sub); d < best {
						best, bt = d, t
					}
				}
			}
		}
	}
	try(c, rs, reach, 1, 4, 2)
	try(bt, rs/4, 1, 0.25, 2, 1)
	try(bt, rs/16, 0.25, 0.1, 2, 1)
	return bt, best
}

// travel is how far move t (fine px) carries the centres of boxes, on
// average, in % of the frame's width.
func travel(t xform, boxes []box) float64 {
	sum := 0.0
	for _, b := range boxes {
		cx, cy := float64(b.x0)+float64(b.w)/2-fineW/2.0, float64(b.y0)+float64(b.h)/2-fineH/2.0
		sum += math.Hypot(((t.s-1)*cx+t.dx)/fineW, ((t.s-1)*cy+t.dy)/fineH)
	}
	if len(boxes) == 0 {
		return 0
	}
	return sum / float64(len(boxes)) * 100
}

// fineTex is the mean |luma gradient| over box b of a fineW x fineH frame.
func fineTex(f []float64, b box) float64 {
	s, n := 0.0, 0
	for y := b.y0; y < b.y0+b.h; y++ {
		for x := b.x0; x < b.x0+b.w; x++ {
			if x+1 < fineW {
				s += math.Abs(f[y*fineW+x+1] - f[y*fineW+x])
				n++
			}
			if y+1 < fineH {
				s += math.Abs(f[(y+1)*fineW+x] - f[y*fineW+x])
				n++
			}
		}
	}
	return s / float64(max(1, n))
}

// A layer row (see Camera) stands only when, over its whole stretch, part
// of the frame truly holds and the rest truly moves. Each part's scale and
// shift is fitted at fineW x fineH from one frame to the next spanFrames
// on, the steps chained over the stretch (a fit with scale is kept only
// when it fits scaleGain times better than a shift alone):
//   - the tiles its steps found holding hold when sharpBlocks of their
//     blocks with detail change by under sharpStill (see holds) from the
//     stretch's first frame to its last, give or take holdTravel % of the
//     frame, while the moving part's fit would have carried them holdTravel
//     % or more; they don't hold when that many blocks have detail and none
//     holds; with too little detail to tell, the steps' judgement stands;
//   - with a part holding (or untold), the rest must travel layerTravel %
//     of the frame or more (less is a hold: the layer only drifts); when it
//     grows or shrinks by layerZoom or more it is a push-in or pull-out on
//     the part that holds, with its factor; by fineScaled or more its scale
//     goes in the note; within sameWidth of its size (the fit's shift
//     tried before its scale, see partFit) it moves, the way its fit
//     carries it, whatever way its tiles' steps seemed to go;
//   - with none holding, the whole frame's chained fit names the move: a
//     hold when it travels under layerTravel %, a pan, tilt, push, pull or
//     drift (as moveOf, on the stretch's whole move) when it explains
//     cameraExplains of the steps' change, unclear otherwise.
//
// Measured on Stampede: over 15.3-16.5 s and 20.4-20.8 s every part drifts
// about 1 %. Codex's phone grows 1.85x over 3.8-4.7 s beside a band that
// holds (a push-in). Timeless's cards slide 20-45 % under a dial and a
// headline whose blocks hold under 1. Codex's phone rises 9.7 % of the
// frame's height at the same width (fitted 1.00x) at 43.1-43.9 s while a
// sheet slides down under it, which its tiles' steps read as growing.
const (
	fineTexture = 2.5 // mean |luma gradient| at fineW x fineH, 0..255
	holdTravel  = 0.5 // % of the frame
	layerTravel = 2.0 // % of the frame
	fineScaled  = 1.1
	fineReach   = 6 // fine px a step's shift is searched within
	scaleGain   = 2.5
	layerZoom   = 1.25
	sameWidth   = 0.02
)

// runCheck is a layer row's stretch judged again (see the comment above).
// For a push or pull on the part that holds, scaled are the boxes of the
// part that scales and note says what holds (the row's note says how far,
// see scaleRow); nil otherwise.
type runCheck struct {
	move   string
	amount float64
	note   string
	scaled []box
}

// chain is a part's fitted move over a stretch: each step's move (frame
// at[k] to at[k+1]), their sum, and the share of the steps' change they
// explain.
type chain struct {
	at        []int
	steps     []xform
	total     xform
	explained float64
}

// partFit fits the move of boxes over analysis frames [lo, hi] step by step
// (see the comment above).
func (m *Measure) partFit(lo, hi int, boxes []box) chain {
	c, flat := chain{total: xform{1, 0, 0}}, chain{total: xform{1, 0, 0}}
	per := m.spanFrames()
	var d, ds, d0 float64
	for k := lo; k < hi; k += per {
		fa, fb := m.fineFrame(k), m.fineFrame(min(hi, k+per))
		st, dt := fineSearch(fa, fb, boxes, xform{1, 0, 0}, regionScale, fineReach)
		sh, dh := fineSearch(fa, fb, boxes, xform{1, 0, 0}, 0, fineReach)
		c.steps, flat.steps = append(c.steps, st), append(flat.steps, sh)
		c.total, flat.total = c.total.then(st), flat.total.then(sh)
		c.at = append(c.at, k)
		d += dt
		ds += dh
		d0 += fineDist(fa, fb, xform{1, 0, 0}, boxes)
	}
	c.at = append(c.at, hi)
	flat.at = c.at
	// A change of scale must fit clearly better than a shift alone: a
	// layer sliding in new content seems to scale a little each step.
	if ds <= scaleGain*d {
		c, d = flat, ds
	}
	if d0 > 0 {
		c.explained = max(0, 1-d/d0)
	}
	return c
}

// wholeMove names the whole frame's move t over a stretch (see moveOf, on
// its whole amounts) and how far it goes, as CameraMove's Amount.
func wholeMove(t xform) (string, float64) {
	pan, tilt, zoom := t.dx/fineW*100, t.dy/fineH*100, -math.Log(t.s)*100/2
	switch mv := moveOf(pan, tilt, zoom); mv {
	case MovePanLeft, MovePanRight:
		return mv, math.Abs(pan)
	case MoveTiltUp, MoveTiltDown:
		return mv, math.Abs(tilt)
	case MovePushIn, MovePullOut:
		return mv, (math.Exp(math.Abs(zoom)*2/100) - 1) * 100
	case MoveDrift:
		return mv, math.Hypot(pan, tilt)
	default:
		return mv, 0
	}
}

// What the parts found holding show of holding still while the rest moves
// (see holds).
const (
	holdUnseen = iota // too little detail to tell
	holdNot
	holdStill
)

// The hold is checked on stillW x stillH luma stills of the stretch's two
// ends, in sharpBlock-pixel blocks: a block has detail when its values
// span sharpContrast or more at both ends (a thin line on a plain ground
// does), and holds when it changes by under sharpStill (mean |Δ|) from one
// end to the other. Measured on Timeless: its dial's thin ticks and its
// headline hold under 1 while cards slide under them.
const (
	stillW, stillH = 640, 360
	sharpBlock     = 16
	sharpContrast  = 12.0
	sharpStill     = 2.0
	sharpBlocks    = 2 // blocks that hold, or have detail, to tell
)

// sharpLuma is analysis frame i as a stillW x stillH luma still, from the
// video; nil when it can't be read.
func (m *Measure) sharpLuma(i int) []float64 {
	m.prefetch([]int{i})
	return m.sharp[i]
}

// prefetch reads the sharp stills of analysis frames ks not read yet, a few
// ffmpeg processes at a time.
func (m *Measure) prefetch(ks []int) {
	if m.sharp == nil {
		m.sharp = map[int][]float64{}
	}
	var todo []int
	for _, k := range ks {
		if _, ok := m.sharp[k]; !ok && !slices.Contains(todo, k) {
			todo = append(todo, k)
		}
	}
	got := make([][]float64, len(todo))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for n, k := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if m.src == "" {
				return
			}
			if px, err := ff.Frame(m.src, m.SourceFPS(), m.SourceFrameOf(k), stillW, stillH); err == nil {
				out := make([]float64, stillW*stillH)
				for p := range out {
					out[p] = 0.299*float64(px[3*p]) + 0.587*float64(px[3*p+1]) + 0.114*float64(px[3*p+2])
				}
				got[n] = out
			}
		}()
	}
	wg.Wait()
	for n, k := range todo {
		m.sharp[k] = got[n]
	}
}

// holds says what the tiles in held show over the chain mv's stretch:
// holdStill when sharpBlocks of their blocks with detail hold while mv
// would have carried them holdTravel % of the frame or more, holdNot when
// that many have detail and none holds, holdUnseen otherwise (too little
// detail to tell, or no still to read).
func (m *Measure) holds(held [tilesX * tilesY]bool, mv chain) int {
	a, b := m.sharpLuma(mv.at[0]), m.sharpLuma(mv.at[len(mv.at)-1])
	if a == nil || b == nil {
		return holdUnseen
	}
	detail, still := 0, 0
	for i, h := range held {
		if !h {
			continue
		}
		tx, ty := i%tilesX, i/tilesX
		for y := ty * stillH / tilesY; y+sharpBlock <= (ty+1)*stillH/tilesY; y += sharpBlock {
			for x := tx * stillW / tilesX; x+sharpBlock <= (tx+1)*stillW/tilesX; x += sharpBlock {
				q := box{x * fineW / stillW, y * fineH / stillH, max(1, sharpBlock*fineW/stillW), max(1, sharpBlock*fineH/stillH)}
				if travel(mv.total, []box{q}) < holdTravel {
					continue
				}
				if sharpSpan(a, x, y) < sharpContrast || sharpSpan(b, x, y) < sharpContrast {
					continue
				}
				detail++
				if sharpDiff(a, b, x, y) < sharpStill {
					still++
				}
			}
		}
	}
	switch {
	case still >= sharpBlocks:
		return holdStill
	case detail >= sharpBlocks:
		return holdNot
	}
	return holdUnseen
}

// sharpSpan is the range of values in the block at x, y of a sharp still.
func sharpSpan(f []float64, x0, y0 int) float64 {
	lo, hi := 255.0, 0.0
	for y := y0; y < y0+sharpBlock; y++ {
		for _, v := range f[y*stillW+x0 : y*stillW+x0+sharpBlock] {
			lo, hi = min(lo, v), max(hi, v)
		}
	}
	return hi - lo
}

// sharpDiff is the mean |a - b| over the block at x, y of b, the least of
// a shifted by up to holdTravel % of the frame each way (a part holding
// still may shimmer by a pixel).
func sharpDiff(a, b []float64, x0, y0 int) float64 {
	rx, ry := int(math.Round(holdTravel/100*stillW)), int(math.Round(holdTravel/100*stillH))
	best := math.Inf(1)
	for dy := -ry; dy <= ry; dy++ {
		for dx := -rx; dx <= rx; dx++ {
			if x0+dx < 0 || y0+dy < 0 || x0+dx+sharpBlock > stillW || y0+dy+sharpBlock > stillH {
				continue
			}
			s := 0.0
			for y := y0; y < y0+sharpBlock; y++ {
				for x := x0; x < x0+sharpBlock; x++ {
					s += math.Abs(a[(y+dy)*stillW+x+dx] - b[y*stillW+x])
				}
			}
			best = min(best, s/(sharpBlock*sharpBlock))
		}
	}
	return best
}

// checkLayer judges a layer row over analysis frames [lo, hi] again, given
// the tiles its steps found holding (see the comment above); note is the
// row's note, kept when it stays a layer.
func (m *Measure) checkLayer(lo, hi int, held [tilesX * tilesY]bool, note string) runCheck {
	if hi <= lo {
		return runCheck{MoveLayer, 0, note, nil}
	}
	a, b := m.fineFrame(lo), m.fineFrame(hi)
	var textured, moving []box
	for i := range held {
		t := fineTile(i)
		if fineTex(a, t) < fineTexture && fineTex(b, t) < fineTexture {
			continue
		}
		textured = append(textured, t)
		if !held[i] {
			moving = append(moving, t)
		}
	}
	if len(moving) > 0 {
		mv := m.partFit(lo, hi, moving)
		// A part with too little detail to tell keeps its steps' judgement.
		shown := m.holds(held, mv)
		far := travel(mv.total, moving)
		if shown != holdNot {
			if far < layerTravel {
				return runCheck{MoveHold, 0, "the parts that seem to move travel under 2% of the frame: no move", nil}
			}
			f := 1 / mv.total.s
			switch {
			case f >= layerZoom || f <= 1/layerZoom:
				// Most of the frame scaling about a part that holds: a push or
				// pull on it.
				// Its factor and note come with the row's (see scaleRow).
				move := MovePushIn
				if f < 1 {
					move = MovePullOut
				}
				return runCheck{move, scaleAmount(f), holdsPart(note), moving}
			case f >= fineScaled || f <= 1/fineScaled:
				note += fmt.Sprintf(", its scale changing %.2fx", f)
			}
			// Which way it goes, by its fit. A part that keeps its width moves,
			// though its tiles' steps go two ways (a phone rising as a sheet
			// slides down under it reads as spreading out).
			way := moveFacts{sx: mv.total.dx * rgbW / fineW, sy: mv.total.dy * rgbH / fineH}.direction()
			const rest = " while the rest "
			if i := strings.Index(note, rest); i >= 0 && (strings.HasPrefix(note[i+len(rest):], "moves ") || math.Abs(math.Log(f)) < math.Log(1+sameWidth)) {
				tail := note[i+len(rest):]
				if j := strings.Index(tail, ","); j >= 0 {
					tail = tail[j:]
				} else {
					tail = ""
				}
				note = note[:i] + rest + "moves " + way + tail
				far = m.mainTravel(lo, hi, moving, mv.total, far)
			}
			return runCheck{MoveLayer, far, note, nil}
		}
	}
	whole := m.partFit(lo, hi, textured)
	switch {
	case len(textured) == 0:
		return runCheck{MoveUnclear, 0, "no part with detail to follow", nil}
	case whole.explained < cameraExplains:
		return runCheck{MoveUnclear, 0, "no part holds still and no whole-frame move explains the change", nil}
	case travel(whole.total, textured) < layerTravel:
		return runCheck{MoveHold, 0, "no part holds still and the picture drifts under 2% of the frame: no move", nil}
	}
	mv, amount := wholeMove(whole.total)
	return runCheck{mv, amount, "no part holds still: the whole frame moves, by its fit step by step", nil}
}

// mainTravel is how far the main part of a layer that moves at the same
// width travels, in % of the frame: refitted on the moving tiles whose own
// fit goes the way t (the moving part's fit) does, since parts going
// another way (a sheet sliding down under a rising phone) pull the joint
// fit short; far when no tile goes that way.
func (m *Measure) mainTravel(lo, hi int, moving []box, t xform, far float64) float64 {
	var with []box
	for _, b := range moving {
		c := m.partFit(lo, hi, []box{b})
		if c.total.dx*t.dx+c.total.dy*t.dy > 0 {
			with = append(with, b)
		}
	}
	if len(with) == 0 || len(with) == len(moving) {
		return far
	}
	c := m.partFit(lo, hi, with)
	return max(far, travel(xform{1, c.total.dx, c.total.dy}, with))
}

// holdsPart is the part of a layer row's note saying what holds ("the top
// row holds still").
func holdsPart(note string) string {
	if i := strings.Index(note, " while "); i >= 0 {
		return note[:i]
	}
	return note
}

// heldChange finds where something arrives on a held picture over analysis
// frames [lo, hi) (text typing on, a mark drawing on: see arrivals, kept by
// Detail): from stepTake before the first arrival to the last, or to hi
// when the last comes within stepStay of it (an arrival there can't be
// told: what arrives must stay stepStay), ok false when nothing arrives (or
// Detail never ran).
func (m *Measure) heldChange(lo, hi int) (from, to int, ok bool) {
	first, last := -1, -1
	for _, k := range m.arrived {
		if k >= lo && k < hi {
			if first < 0 {
				first = k
			}
			last = k
		}
	}
	if first < 0 {
		return 0, 0, false
	}
	to = min(hi, last+1)
	if hi-last <= int(math.Round(stepStay*m.FPS)) {
		to = hi
	}
	return max(lo, first-int(math.Round(stepTake*m.FPS))), to, true
}
