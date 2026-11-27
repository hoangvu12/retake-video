package analyze

import "math"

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
// Things leaving are not counted: a camera pushing in blurs edges away.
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
)

// edgeMap fills cells (edgeCells shares, 0..1) from one grey frame at
// edgeW×edgeH.
func edgeMap(g []byte, cells []float32) {
	for i := range cells {
		cells[i] = 0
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
			if gx+gy <= edgeLevel {
				continue
			}
			// Weighted up to twice the level, so faint lines count little
			// and an edge near the level does not flicker in and out whole.
			wt := min(1, float32(gx+gy-edgeLevel)/edgeLevel)
			fx := (float32(x)+0.5)/edgeCell - 0.5
			x0 := int(math.Floor(float64(fx)))
			wx := fx - float32(x0)
			put := func(cx, cy int, v float32) {
				cx, cy = max(0, min(edgeCols-1, cx)), max(0, min(edgeRows-1, cy))
				cells[cy*edgeCols+cx] += v
			}
			put(x0, y0, wt*(1-wx)*(1-wy))
			put(x0+1, y0, wt*wx*(1-wy))
			put(x0, y0+1, wt*(1-wx)*wy)
			put(x0+1, y0+1, wt*wx*wy)
		}
	}
	for i := range cells {
		cells[i] /= edgeCell * edgeCell
	}
}

// arrivals returns, per analysed frame k, whether something arrived on
// screen at k: the first frame showing it settled (see the comment at the
// top). It is false everywhere when Detail has not run.
func (m *Measure) arrivals(scenes []Scene) []bool {
	n := m.Frames
	out := make([]bool, n)
	if len(m.edges) != n*edgeCells {
		return out
	}
	h := max(2, int(math.Round(stepHold*m.FPS)))
	w := max(1, int(math.Round(stepTake*m.FPS)))
	if n < 2*h+1 {
		return out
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
	// steps[k]: the cells that rose and settled at k.
	steps := make([]int, n)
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
					}
					last = k
					break
				}
			}
		}
	}
	r := max(1, int(math.Round(stepRise*m.FPS)))
	for k, s := range steps {
		out[k] = s >= stepCells && float64(s) < localShare*edgeCells && m.Dist(k-r, k) < stepMove
	}
	return out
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
	arrived := m.arrivals(scenes)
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
