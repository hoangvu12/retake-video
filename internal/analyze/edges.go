package analyze

import (
	"math"
	"slices"
)

// Changing stretches: where something arrived on screen (text typing on,
// squares appearing one by one, a countdown ticking) at more than one moment
// between two sampled frames, so a state between them was never sampled.
//
// What arrives is told apart from what merely moves by its edges. Every
// analysed frame's grey picture at edgeW×edgeH is reduced to an edge map:
// per cell of a edgeCols×edgeRows grid, the share of its pixels on an edge
// (a pixel whose horizontal plus vertical difference across it is over
// edgeLevel, counted in full from twice that), each edge pixel shared
// between the four nearest cell centres by distance.
//
// A cell rises at frame k when it held one level over the stepHold before
// (to within stepFlat of the rise), went up by edgeStep or more within
// stepTake, and held the new level from k for stepStay (to within stepFlat
// again; or to the next scene change, if sooner, but at least stepHold). And
// the rise must look like something landing, not something passing:
//   - sharp: stepSharp of it came within two frames (an edge sweeping
//     across the cell, as on a turning shape, comes bit by bit);
//   - boxed: the cell's neighbourhood, stepNear cells around, gained stepBox
//     of it too (an edge that slid in from the next cell took it from there);
//   - fresh: the cell did not hold that level over the stepPast before (a
//     pulse comes back to the levels it had).
//
// Things leaving are not counted as rises: a camera pushing in blurs edges
// away. A moment that settles is a leaving when far more cells lost their
// ink than gained it (see leavingShare), unless it is mostly a region
// dimming with its detail kept (the backdrop of a menu opening: an arrival)
// or brightening back (the menu closing: a leaving); see dimmed. A leaving
// starts where its ink starts to go (see goesFrom).
//
// A one-frame change inside a scene over jumpCover of the frame (a window
// landing, a phone screen swapping) moves the picture too much to pass as a
// step of ink and too little to be a cut: it is an arrival (or a leaving)
// of its own at that frame (see jumped).
//
// An arrival's onset is the first frame its ink shows in, walked back over
// the frames where the cell's faint ink (edges from faintLevel) was already
// rising: a caption fading in shows before it counts as an edge.
//
// Something arrived at k when stepCells cells or more rose there, but fewer
// than localShare of all of them (more is a change of the whole picture),
// and the picture moved less than stepMove over the stepRise to k (a fast
// camera move is not something arriving). Nothing counts within a scene
// change, from where it begins to stepHold after it settles. A stretch
// between two sampled frames (or a film end) is changing when things arrived
// in it at moments stepRise or more apart: the frame at its end shows the
// last of them, and nothing shows the state before it. Stretches that meet
// are joined.
//
// Measured on the fixtures and three launch films (Stampede, Timeless,
// Codex): typing (letters every 0.08-0.2 s, even 14 px ones under a
// drifting camera), squares built one by one and captions writing on are
// caught; a turning test card, a pulsing ring, a pan and push over a still
// picture, Stampede's turning globe with its orbit lines and its pulsing
// logo are not.
const (
	edgeW, edgeH = 960, 540
	edgeCell     = 15
	edgeCols     = edgeW / edgeCell
	edgeRows     = edgeH / edgeCell
	edgeCells    = edgeCols * edgeRows
	edgeLevel    = 48
	edgeStep     = 0.03

	stepRise  = 0.1 // seconds
	stepHold  = 0.4 // seconds
	stepTake  = 0.3 // seconds
	stepStay  = 0.8 // seconds
	stepPast  = 1.5 // seconds
	stepFlat  = 0.3 // of the rise
	stepBox   = 0.5 // of the rise
	stepSharp = 0.4 // of the rise
	stepNear  = 2   // cells
	stepMove  = 6.0 // Dist, 0..255
	stepCells = 2

	localShare = 0.25

	// An arrival's onset is the first frame one of its cells, or a cell
	// within onsetNear of one rising just before it, is over its level before
	// by onsetTrace and onsetShare of its rise (see arrivals).
	onsetTrace = 0.005
	onsetShare = 0.02
	onsetNear  = stepNear + 1 // cells
	// faintLevel is the edge level of the faint map (see edgeMap): ink that
	// shows before it counts as an edge, a caption's first frames fading in.
	faintLevel = 16
	// A moment where over leavingShare times as many cells lose their ink
	// (to under goneShare of it) as gain it is mostly something leaving (a
	// headline typing off as the picture behind it sharpens): its row says
	// so. A cell keeping more of its ink was reshaped or dimmed, not left.
	leavingShare = 8.0
	goneShare    = 0.25
	// A leaving starts where its cells' brightness has gone goesShare of the
	// way (a headline visibly dimming, not the flicker of the picture behind
	// it), at the earliest goesEarliest of its cells (see goesFrom).
	goesShare    = 0.25
	goesEarliest = 0.1
	// A one-frame change inside a scene over jumpCover of the frame (the
	// share of blocks that moved, as for cuts, which need coverMin) with a
	// change of jumpWhole or more is an arrival in its own right: a window
	// landing, a phone screen swapping (see jumped).
	jumpCover = 0.1
	jumpWhole = 4.0
	jumpCalm  = 0.3
	// A region dimming (or brightening back) keeps its detail: see dimmed.
	dimArea   = 0.03
	dimDetail = 0.1
	dimCorr   = 0.75
	dimRatio  = 0.85
	dimLevel  = 24 // of 255: a pixel changed this much is part of the change
)

// edgeMap fills cells (edgeCells shares, 0..1) from one grey frame at
// edgeW×edgeH, and faint the same at faintLevel: ink too faint to count as
// an edge yet, the first frames of a caption fading in.
func edgeMap(g []byte, cells, faint []float32) {
	for i := range cells {
		cells[i], faint[i] = 0, 0
	}
	const w, h = edgeW, edgeH
	for y := 1; y < h-1; y++ {
		fy := (float32(y)+0.5)/edgeCell - 0.5
		y0 := int(math.Floor(float64(fy)))
		wy := fy - float32(y0)
		for x := 1; x < w-1; x++ {
			p := y*w + x
			gx := int(g[p+1]) - int(g[p-1])
			gy := int(g[p+w]) - int(g[p-w])
			if gx < 0 {
				gx = -gx
			}
			if gy < 0 {
				gy = -gy
			}
			if gx+gy <= faintLevel {
				continue
			}
			fx := (float32(x)+0.5)/edgeCell - 0.5
			x0 := int(math.Floor(float64(fx)))
			wx := fx - float32(x0)
			put := func(to []float32, wt float32) {
				at := func(cx, cy int, v float32) {
					cx, cy = max(0, min(edgeCols-1, cx)), max(0, min(edgeRows-1, cy))
					to[cy*edgeCols+cx] += v
				}
				at(x0, y0, wt*(1-wx)*(1-wy))
				at(x0+1, y0, wt*wx*(1-wy))
				at(x0, y0+1, wt*(1-wx)*wy)
				at(x0+1, y0+1, wt*wx*wy)
			}
			// Weighted up to twice the level, so faint lines count little
			// and an edge near the level does not flicker in and out whole.
			put(faint, min(1, float32(gx+gy-faintLevel)/faintLevel))
			if gx+gy > edgeLevel {
				put(cells, min(1, float32(gx+gy-edgeLevel)/edgeLevel))
			}
		}
	}
	for i := range cells {
		cells[i] /= edgeCell * edgeCell
		faint[i] /= edgeCell * edgeCell
	}
}

// arrivals returns, per analysed frame k, whether something arrived on
// screen at k: the first frame showing it settled (see the comment at the
// top). It is false everywhere when Detail has not run.
func (m *Measure) arrivals(scenes []Scene) (out []bool, shows []int, leaving []bool) {
	n := m.Frames
	out = make([]bool, n)
	if len(m.edges) != n*edgeCells {
		return out, nil, nil
	}
	h := max(2, int(math.Round(stepHold*m.FPS)))
	w := max(1, int(math.Round(stepTake*m.FPS)))
	if n < 2*h+1 {
		return out, nil, nil
	}
	// Frames in a scene change, from where it begins to stepHold after it
	// settles.
	busy := make([]bool, n)
	from := make([]int, n) // the frame each frame's scene settled at
	for _, s := range scenes[min(1, len(scenes)):] {
		start := m.clamp(int(math.Round(s.Start * m.FPS)))
		for j := max(0, min(s.first, start)); j <= min(n-1, start+h); j++ {
			busy[j] = true
		}
		for j := start; j < n; j++ {
			from[j] = start
		}
	}
	// until: the first busy frame from each frame on (n if none).
	until := make([]int, n+1)
	until[n] = n
	for j := n - 1; j >= 0; j-- {
		until[j] = until[j+1]
		if busy[j] {
			until[j] = j
		}
	}
	p := max(h, int(math.Round(stepStay*m.FPS)))
	// spans gives each cell's least and most over the l frames from f.
	spans := func(l int) (lo, hi []float32) {
		lo = make([]float32, max(0, n-l+1)*edgeCells)
		hi = make([]float32, len(lo))
		for f := 0; f+l <= n; f++ {
			for c := range edgeCells {
				a, b := float32(math.Inf(1)), float32(math.Inf(-1))
				for g := f; g < f+l; g++ {
					x := m.edges[g*edgeCells+c]
					a, b = min(a, x), max(b, x)
				}
				lo[f*edgeCells+c], hi[f*edgeCells+c] = a, b
			}
		}
		return lo, hi
	}
	lo, hi := spans(h)
	stayLo, stayHi := spans(p)
	// boxed: whether the cell's neighbourhood (stepNear cells around) gained
	// stepBox*d or more on average between the h frames up to j and the h
	// frames from k.
	boxed := func(c, j, k int, d float32) bool {
		cx, cy := c%edgeCols, c/edgeCols
		var before, after float32
		for y := max(0, cy-stepNear); y <= min(edgeRows-1, cy+stepNear); y++ {
			for x := max(0, cx-stepNear); x <= min(edgeCols-1, cx+stepNear); x++ {
				for g := range h {
					before += m.edges[(j-g)*edgeCells+y*edgeCols+x]
					after += m.edges[(k+g)*edgeCells+y*edgeCols+x]
				}
			}
		}
		return (after-before)/float32(h) >= stepBox*d
	}
	// sharp: whether stepSharp*d or more of the cell's rise from j to k came
	// within two frames.
	sharp := func(c, j, k int, d float32) bool {
		for f := j; f < k; f++ {
			if m.edges[min(k, f+2)*edgeCells+c]-m.edges[f*edgeCells+c] >= stepSharp*d {
				return true
			}
		}
		return false
	}
	// fresh: whether the cell did not hold the level it rose to (aLo..aHi,
	// give or take stepBox*d) for stepHold anywhere over the stepPast before
	// j in its scene.
	l := int(math.Round(stepPast * m.FPS))
	fresh := func(c, j int, d, aLo, aHi float32) bool {
		for f := max(from[j], j-l); f+h-1 < j; f++ {
			pLo, pHi := lo[f*edgeCells+c], hi[f*edgeCells+c]
			if pHi-pLo <= stepFlat*d && pLo >= aLo-stepBox*d && pHi <= aHi+stepBox*d {
				return false
			}
		}
		return true
	}
	// steps[k]: the cells that rose and settled at k; rises, every cell's rise
	// with the first frame showing it (its onset), counted or not.
	steps := make([]int, n)
	type rise struct{ k, c, onset int }
	var rises []rise
	faint := len(m.faint) == len(m.edges)
	for c := range edgeCells {
		last := -1 // the frame the cell last settled at, counted once
		for j := h - 1; j+1+h <= n; j++ {
			if busy[j] {
				continue
			}
			b := (j-h+1)*edgeCells + c
			bLo, bHi := lo[b], hi[b]
			for k := j + 1; k <= j+w && k+h <= until[j]; k++ {
				// What follows stays for stepStay, or up to the next scene
				// change if that comes first (but at least stepHold).
				a := k*edgeCells + c
				aLo, aHi := lo[a], hi[a]
				if k+p <= until[j] {
					aLo, aHi = stayLo[a], stayHi[a]
				}
				d := aLo - bHi
				if d >= edgeStep && bHi-bLo <= stepFlat*d && aHi-aLo <= stepFlat*d && sharp(c, j, k, d) {
					if k != last && boxed(c, j, k, d) && fresh(c, j, d, aLo, aHi) {
						steps[k]++
						// The first frame the new ink shows in: over its level
						// before by more than a trace, as an edge or, fainter,
						// in the faint map.
						onset := k
						for f := j + 1; f < k; f++ {
							if m.edges[f*edgeCells+c]-bHi > max(onsetTrace, onsetShare*d) {
								onset = f
								break
							}
						}
						if faint {
							onset = m.faintOnset(c, onset, k, w, from[j])
						}
						rises = append(rises, rise{k, c, onset})
					}
					last = k
					break
				}
			}
		}
	}
	// gone(b, k): the cells whose ink went away clearly (by edgeStep, to
	// under goneShare of what it was) from the stepHold from b to the
	// stepHold from k, within the scene.
	gone := func(b, k int) int {
		if b < 0 || b < from[k] || k+h > n || until[b] < k+h {
			return 0
		}
		count := 0
		for c := range edgeCells {
			x, y := lo[b*edgeCells+c], hi[k*edgeCells+c]
			if x-y >= edgeStep && y < goneShare*x {
				count++
			}
		}
		return count
	}
	// held(k): the frame a moment at k is judged settled at, a stepHold on
	// or the last before the next scene change begins.
	held := func(k int) int {
		f := k
		for f+1 < min(n, k+h) && !inChange(scenes, m, f+1) {
			f++
		}
		return f
	}
	r := max(1, int(math.Round(stepRise*m.FPS)))
	leaving = make([]bool, n)
	for k, s := range steps {
		out[k] = s >= stepCells && float64(s) < localShare*edgeCells && m.Dist(k-r, k) < stepMove
		if out[k] {
			leaving[k] = m.inkGoes(k-w, held(k), s, gone(k-w-h+1, k))
		}
	}
	// One-frame changes inside a scene (see jumped): too big for a step of
	// ink (the picture moved more than stepMove), too small for a cut.
	jump := make([]bool, n)
	for k := 1; k < n; k++ {
		if inChange(scenes, m, k-1) || inChange(scenes, m, k) || from[k-1] != from[k] || !m.jumped(k) {
			continue
		}
		up, down := 0, 0
		for c := range edgeCells {
			x, y := m.edges[(k-1)*edgeCells+c], m.edges[k*edgeCells+c]
			if y-x >= edgeStep {
				up++
			}
			if x-y >= edgeStep && y < goneShare*x {
				down++
			}
		}
		if up+down < stepCells {
			continue
		}
		out[k], jump[k] = true, true
		leaving[k] = m.inkGoes(k-1, held(k), up, down)
	}
	// Each arrival shows from the first frame its cells show their ink, and
	// so do cells next to them (within onsetNear) rising alone over the
	// stepTake before it: a first letter typed is too small to count by
	// itself.
	shows = make([]int, n)
	for k := range shows {
		shows[k] = k
	}
	near := func(a, b int) bool {
		return max(abs(a%edgeCols-b%edgeCols), abs(a/edgeCols-b/edgeCols)) <= onsetNear
	}
	for _, x := range rises {
		for k := x.k; k <= min(n-1, x.k+w); k++ {
			if !out[k] || jump[k] || from[x.onset] != from[k] || x.onset >= shows[k] {
				continue
			}
			if slices.ContainsFunc(rises, func(y rise) bool { return y.k == k && near(x.c, y.c) }) {
				shows[k] = x.onset
			}
		}
	}
	// A leaving shows from the first frame its ink starts to go: what goes
	// often dims before it is gone.
	for k := range n {
		if leaving[k] && !jump[k] {
			shows[k] = min(shows[k], m.goesFrom(k, w, h, from[k]))
		}
	}
	return out, shows, leaving
}

// inChange says whether analysis frame j lies in a change into a scene,
// from where it begins up to the frame before the scene starts.
func inChange(scenes []Scene, m *Measure, j int) bool {
	for _, s := range scenes[min(1, len(scenes)):] {
		start := m.clamp(int(math.Round(s.Start * m.FPS)))
		if j >= min(s.first, start-1) && j < start {
			return true
		}
	}
	return false
}

// jumped says whether the picture changed in one frame at k (from k-1)
// over jumpCover or more of the frame, against calm frames either side (the
// kit's spike test, at a lower floor, and the frame's change just before
// and just after under jumpCalm of it: a camera starting or stopping a
// move changes on), stayed changed (no flash), and moved the picture by
// stepMove or more: less is a step of ink, or a drifting camera's jitter.
func (m *Measure) jumped(k int) bool {
	i := k - 1
	if i < 0 || i >= len(m.Whole) || m.Cover[i] < jumpCover {
		return false
	}
	w := m.Whole
	nb := append(slices.Clone(w[max(0, i-3):i]), w[i+1:min(len(w), i+4)]...)
	if len(nb) == 0 || w[i] < jumpWhole || w[i] <= spikeFactor*median(nb)+spikeAdd ||
		i > 0 && w[i-1] >= jumpCalm*w[i] || i+1 < len(w) && w[i+1] >= jumpCalm*w[i] {
		return false
	}
	return m.Dist(k-1, min(m.Frames-1, k+2)) >= 0.5*m.Dist(k-1, k) && m.Dist(k-1, k) >= stepMove
}

// inkGoes says whether a moment from frame b to frame k (where it has
// settled: a fade-out dims its region too, but on to nothing), where s
// cells gained ink and gone cells lost it, is mostly something leaving: far
// more cells lost their ink than gained it (leavingShare), unless the change
// is mostly a region dimming (the backdrop of something opening over it: an
// arrival) or brightening back (it closing: a leaving).
func (m *Measure) inkGoes(b, k, s, gone int) bool {
	switch m.dimmed(b, k) {
	case -1:
		return false
	case 1:
		return true
	}
	return float64(gone) > leavingShare*float64(s)
}

// dimmed says whether the picture's change from frame b to frame k is
// mostly one region dimming (-1) or brightening back (1) with its detail
// kept: over the pixels of the 80x45 frame changed by dimLevel or more (at
// least dimArea of the frame), the two pictures follow each other
// (correlation dimCorr or more) and one's spread is under dimRatio of the
// other's, which has detail (a spread of dimDetail of its mean or more). A
// dimming may pull toward black or toward grey (a veil): it is the detail
// fading, not the mean falling. 0 otherwise.
func (m *Measure) dimmed(b, k int) int {
	if b < 0 || k >= m.Frames || len(m.fine) != m.Frames*fineBytes {
		return 0
	}
	x, y := m.fine[b*fineBytes:(b+1)*fineBytes], m.fine[k*fineBytes:(k+1)*fineBytes]
	var n, sx, sy, sxx, syy, sxy float64
	for i := range fineBytes {
		a, c := float64(x[i]), float64(y[i])
		if math.Abs(a-c) < dimLevel {
			continue
		}
		n++
		sx, sy, sxx, syy, sxy = sx+a, sy+c, sxx+a*a, syy+c*c, sxy+a*c
	}
	if n < dimArea*fineBytes {
		return 0
	}
	mx, my := sx/n, sy/n
	vx, vy := sxx/n-mx*mx, syy/n-my*my
	if vx <= 0 || vy <= 0 || (sxy/n-mx*my)/math.Sqrt(vx*vy) < dimCorr {
		return 0
	}
	dx, dy := math.Sqrt(vx), math.Sqrt(vy)
	switch {
	case dx >= dimDetail*mx && dy < dimRatio*dx:
		return -1
	case dy >= dimDetail*my && dx < dimRatio*dy:
		return 1
	}
	return 0
}

// faintOnset walks a rise's onset (frame e, its ink settling at k) back
// over the frames where cell c's faint ink (see edgeMap) rose from the
// frame before by a trace of its level at k, up to a stepTake (w frames)
// and within the scene (from frame from): a caption's first frames fading
// in show there before they count as edges.
func (m *Measure) faintOnset(c, e, k, w, from int) int {
	tr := max(onsetTrace, onsetShare*m.faint[k*edgeCells+c])
	f := e
	for f-2 >= max(from, e-w-1) && m.faint[(f-1)*edgeCells+c]-m.faint[(f-2)*edgeCells+c] > tr {
		f--
	}
	return f
}

// goesFrom is the first frame a leaving at k starts to go. Its cells are
// those whose ink went (by edgeStep, to under goneShare of it) from their
// most over the stepTake and stepHold (w and h frames) before k, within
// the scene (from frame from), to the stepHold from k: the frames the
// leaving is measured over. Each starts going after the frame of that
// window where its brightness (the 80x45 luma pixels it covers) was
// farthest from where it ends, a stepHold on, once it has gone goesShare
// of the way: a headline dimming shows there while its edges, still sharp,
// hold. The leaving starts at the earliest goesEarliest of its cells (the
// stepCells-th at least: one cell is noise).
func (m *Measure) goesFrom(k, w, h, from int) int {
	if k+h > m.Frames {
		return k
	}
	l := w + h - 1
	var starts []int
	for c := range edgeCells {
		top, at := float32(-1), k
		for g := max(from, k-l); g <= k; g++ {
			if v := m.edges[g*edgeCells+c]; v > top {
				top, at = v, g
			}
		}
		after := float32(0)
		for g := k; g < k+h; g++ {
			after = max(after, m.edges[g*edgeCells+c])
		}
		if top-after < edgeStep || after >= goneShare*top {
			continue
		}
		level := func(g int) float32 { return m.edges[g*edgeCells+c] }
		if len(m.fine) == m.Frames*fineBytes {
			cx, cy := c%edgeCols, c/edgeCols
			x0, x1 := cx*edgeCell*fineW/edgeW, min(fineW, ((cx+1)*edgeCell*fineW+edgeW-1)/edgeW)
			y0, y1 := cy*edgeCell*fineH/edgeH, min(fineH, ((cy+1)*edgeCell*fineH+edgeH-1)/edgeH)
			level = func(g int) float32 {
				var s float32
				for y := y0; y < y1; y++ {
					for x := x0; x < x1; x++ {
						s += float32(m.fine[g*fineBytes+y*fineW+x])
					}
				}
				return s / float32((y1-y0)*(x1-x0)*255)
			}
		}
		// From the frame of the window farthest from where it ends, on the
		// side its edges' most was on: the ink at its fullest.
		ref, end := level(at), level(min(m.Frames-1, k+h-1))
		for g := max(from, k-l); g <= k; g++ {
			if v := level(g); (v-end)*(ref-end) > 0 && math.Abs(float64(v-end)) > math.Abs(float64(ref-end)) {
				ref, at = v, g
			}
		}
		for g := at + 1; g <= k; g++ {
			if d := level(g) - ref; d*(end-ref) > 0 && math.Abs(float64(d)) >= goesShare*math.Abs(float64(end-ref)) {
				starts = append(starts, g)
				break
			}
		}
	}
	if len(starts) < stepCells {
		return k
	}
	slices.Sort(starts)
	return starts[max(stepCells, int(goesEarliest*float64(len(starts))))-1]
}

// Changing is a stretch between sampled frames where something arrived on
// screen at more than one moment, so it showed something no sampled frame
// shows: worth a closer look. Its ends are sampled frames or the film's ends
// (seconds, to the millisecond), with the indexes of the scenes it overlaps.
type Changing struct {
	From, To float64
	Scenes   []int
}

// ChangingStretches lists the stretches between the picked frames (analysis
// frame indexes, sorted), and from the film's start and to its end, where
// things arrived at more than one moment (see the comment at the top).
// Detail must have run.
func (m *Measure) ChangingStretches(picks []int, scenes []Scene) []Changing {
	n, fps := m.Frames, m.FPS
	r := max(1, int(math.Round(stepRise*fps)))
	arrived, _, _ := m.arrivals(scenes)
	ends := append(append([]int{0}, picks...), n)
	sec := func(i int) float64 { return math.Round(float64(i)/fps*1000) / 1000 }
	var out []Changing
	for k := 1; k < len(ends); k++ {
		first, last := -1, -1
		for j := ends[k-1] + 1; j <= min(ends[k], n-1); j++ {
			// What arrived at j shows from j on: the frame at the stretch's
			// end shows the last arrival, and only an earlier one, a moment
			// (stepRise) or more before it, leaves a state unseen.
			if arrived[j] {
				if first < 0 {
					first = j
				}
				last = j
			}
		}
		if first < 0 || last-first < r {
			continue
		}
		from, to := sec(ends[k-1]), sec(ends[k])
		if ends[k] == n {
			to = math.Round(m.Duration()*1000) / 1000
		}
		if len(out) > 0 && out[len(out)-1].To == from {
			out[len(out)-1].To = to
		} else {
			out = append(out, Changing{From: from, To: to})
		}
	}
	for i := range out {
		out[i].Scenes = []int{}
		for _, s := range scenes {
			if s.Start < out[i].To-1e-6 && s.End > out[i].From+1e-6 {
				out[i].Scenes = append(out[i].Scenes, s.Index)
			}
		}
	}
	return out
}
