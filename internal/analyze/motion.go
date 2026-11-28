package analyze

import (
	"math"
	"runtime"
	"sync"
)

// Step is the camera's move from one analysed frame to the next: the
// scale-and-shift xform (see xform) that best carries the earlier frame onto
// the later one, at 32x18 on softened luma, and D, the mean luma difference
// it leaves (0..255; what the move does not explain).
type Step struct {
	S float64 `json:"s"`
	X float64 `json:"x"` // 32x18 px
	Y float64 `json:"y"`
	D float64 `json:"d"`
}

func (s Step) xform() xform { return xform{s.S, s.X, s.Y} }

// A step is no move when standing still fits within stillSlack (luma,
// 0..255) or stillShare of the best move's fit.
const (
	stillSlack = 0.05
	stillShare = 0.03
)

// stepOf finds the step from luma frame a to luma frame b (see moved).
func stepOf(a, b []float64) Step {
	t, _ := search(a, b, xform{1, 0, 0}, moveStepScale, moveStepX, moveStepY, 1, 1, 0.5)
	t, d := search(a, b, t, moveStepScale/4, 1, 1, 0.25, 1, 0.5)
	// A picture with nothing to hold on to (a plain ground) fits any move
	// about as well as none: keep none unless the move fits clearly better.
	if id := warpDist(a, b, xform{1, 0, 0}, 1, 0); id <= d+max(stillSlack, stillShare*d) {
		t, d = xform{1, 0, 0}, id
	}
	return Step{S: round4(t.s), X: round4(t.dx), Y: round4(t.dy), D: round4(d)}
}

func round4(x float64) float64 { return math.Round(x*1e4) / 1e4 }

// spanSeconds is the stretch a span step (see measureSteps) covers: long
// enough that a slow move shows clearly through the search's finest steps.
const spanSeconds = 0.2

// spanFrames is how many analysed frames a span step covers.
func (m *Measure) spanFrames() int { return max(2, int(math.Round(spanSeconds*m.FPS))) }

// measureSteps finds every frame's step to the next, and its span step: the
// move from it to the frame spanFrames on, searched finely around the
// frame steps between them chained (n-spanFrames of them, none for a
// shorter film). Both a few at a time.
func (m *Measure) measureSteps() (steps, spans []Step) {
	n := m.Frames
	luma := make([][]float64, n)
	for i := range luma {
		luma[i] = m.channels(i, true)
	}
	each := func(count int, fn func(i int)) {
		jobs := make(chan int)
		var wg sync.WaitGroup
		for range max(1, runtime.NumCPU()) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					fn(i)
				}
			}()
		}
		for i := range count {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}
	steps = make([]Step, n-1)
	each(n-1, func(i int) { steps[i] = stepOf(luma[i], luma[i+1]) })
	l := m.spanFrames()
	spans = make([]Step, max(0, n-l))
	each(len(spans), func(i int) {
		t := xform{1, 0, 0}
		for k := i; k < i+l; k++ {
			t = t.then(steps[k].xform())
		}
		a, b := luma[i], luma[i+l]
		t, _ = search(a, b, t, moveStepScale/2, 2, 2, 0.5, 1, 0.5)
		t, d := search(a, b, t, moveStepScale/8, 0.5, 0.5, 0.125, 1, 0.5)
		if id := warpDist(a, b, xform{1, 0, 0}, 1, 0); id <= d+max(stillSlack, stillShare*d) {
			t, d = xform{1, 0, 0}, id
		}
		spans[i] = Step{S: round4(t.s), X: round4(t.dx), Y: round4(t.dy), D: round4(d)}
	})
	return steps, spans
}

// sharpness says how sharp a grey frame (w×h) is along x and along y: the
// energy of luma differences across 2 px over that across 4 px. A sharp edge
// (or fine detail) gives 0.5 or more; the same edge smeared wider than a few
// pixels, as motion blur smears it along the move, gives 0.25. A frame with
// next to no detail along an axis gives 0.5 (nothing to judge by).
func sharpness(g []byte, w, h int) (sx, sy float64) {
	var x1, x2, y1, y2 float64
	for y := 2; y < h-2; y++ {
		for x := 2; x < w-2; x++ {
			p := y*w + x
			d := float64(g[p+1]) - float64(g[p-1])
			x1 += d * d
			d = float64(g[p+2]) - float64(g[p-2])
			x2 += d * d
			d = float64(g[p+w]) - float64(g[p-w])
			y1 += d * d
			d = float64(g[p+2*w]) - float64(g[p-2*w])
			y2 += d * d
		}
	}
	n := float64((w - 4) * (h - 4))
	ratio := func(a, b float64) float64 {
		if b < sharpMin*n {
			return 0.5
		}
		return round4(a / b)
	}
	return ratio(x1, x2), ratio(y1, y2)
}

// sharpMin is the least mean energy of 4 px luma differences (0..255²) a
// frame needs along an axis for its sharpness there to count.
const sharpMin = 4.0
