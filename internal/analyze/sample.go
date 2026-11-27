package analyze

import (
	"math"
	"slices"

	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

// Frame sampling: which frames of the film the agent is shown.
//
// The budget is about SampleRate frames per second of film, at least
// SampleMin and at most SampleMax (posts.design showed its model 24 frames
// of the 27 s Stampede, 0.89 a second). The lower bound gives a short film
// enough frames to see its type and end card; the upper bound keeps a long
// film's token cost near posts.design's (a 2-minute film gets 108; past
// 133 s the rate falls). Scene starts always get a frame, even beyond the
// budget.
//
// Every scene start gets a frame first. The rest are picked one at a time
// where the picture differs most (rgb32x18 distance, the mean or the most any
// one cell moved, so small text appearing counts) from the picked frame
// before it, and from the one after it when there is one (the smaller of the
// two distances counts, so picks land mid-change rather than walking back
// from the end of a long move), then moved to a clearly less blurred frame
// within SampleSnap seconds that still shows what was new. While any stretch longer than UnseenOver between
// picked frames still changes, the pick is made inside such a stretch first.
// No two frames are closer than SampleGap. A frame that differs by less than
// noveltyMin from a neighbouring picked frame would show nothing new, so
// sampling stops early on films that hold still: a held picture is left
// unseen rather than sampled twice.
const (
	SampleRate = 0.9
	SampleMin  = 8
	SampleMax  = 120
	SampleGap  = 0.4  // seconds between any two sampled frames, at least
	SampleSnap = 0.25 // seconds either side searched for the sharpest frame
	// UnseenOver: a stretch longer than this with no sampled frame is unseen.
	UnseenOver = 2.0

	// noveltyMin is the least picture distance (0..255, rgb at 32x18) from
	// the frame before that is worth a frame. Encoder noise on a still
	// picture is under 1; a title appearing or a slow move over a second
	// is several.
	noveltyMin = 3.0
	// localMin is the least change of any one 32x18 cell (0..255, mean of
	// its rgb) that is worth a frame on its own, however still the rest of
	// the picture: small text appearing moves its cells by tens. Encoder noise
	// on a held picture moves a cell by a few at most.
	localMin = 10.0
	localCap = 2.0
	// startPrefer: a scene start keeps its own frame (the first settled
	// picture) unless one within SampleSnap after it is this much sharper.
	startPrefer = 1.25
	// A pick moves to a sharper frame within SampleSnap only when it is
	// snapPrefer times as sharp, and that frame is still at least snapKeep
	// as new (so a pick on text that has just appeared stays on it).
	snapPrefer = 1.05
	snapKeep   = 0.5

	// Sharpness is the variance of the Laplacian of the grey frame at this
	// size (squashed to 16:9 like the other measurements).
	sharpW, sharpH = 384, 216
)

// Budget is the number of frames to sample from a film of dur seconds.
func Budget(dur float64) int {
	return max(SampleMin, min(SampleMax, int(math.Round(SampleRate*dur))))
}

// Sharpness returns, per analysed frame, the variance of the Laplacian of
// its grey picture: higher is sharper.
func (m *Measure) Sharpness(f store.Film) ([]float64, error) {
	out := make([]float64, m.Frames)
	err := ff.EachFrameAt(f.Video, m.FPS, sharpW, sharpH, 1, func(i int, g []byte) {
		if i < len(out) {
			out[i] = laplacianVariance(g, sharpW, sharpH)
		}
	})
	return out, err
}

func laplacianVariance(g []byte, w, h int) float64 {
	var s, ss float64
	n := 0
	for y := 1; y < h-1; y++ {
		for x := 1; x < w-1; x++ {
			p := y*w + x
			l := float64(int(g[p-1]) + int(g[p+1]) + int(g[p-w]) + int(g[p+w]) - 4*int(g[p]))
			s += l
			ss += l * l
			n++
		}
	}
	mean := s / float64(n)
	return ss/float64(n) - mean*mean
}

// Sample picks the frames (analysis frame indexes, in time order) to show
// the agent, given the film's scenes and per-frame sharpness.
func (m *Measure) Sample(scenes []Scene, sharp []float64) []int {
	n, fps := m.Frames, m.FPS
	gap := int(math.Ceil(SampleGap*fps - 1e-9))
	snap := int(math.Floor(SampleSnap*fps + 1e-9))
	budget := Budget(m.Duration())

	var picked []int // sorted
	free := func(i int) bool {
		for _, p := range picked {
			if abs(i-p) < gap {
				return false
			}
		}
		return true
	}
	add := func(i int) {
		k, _ := slices.BinarySearch(picked, i)
		picked = slices.Insert(picked, k, i)
	}

	// One frame at every scene start.
	for k, s := range scenes {
		start := m.clamp(int(math.Round(s.Start * fps)))
		last := min(start+snap, int(math.Round(s.End*fps))-1, n-1)
		if k+1 < len(scenes) {
			last = min(last, int(math.Round(scenes[k+1].Start*fps))-gap)
		}
		best := start
		for j := start + 1; j <= last; j++ {
			if sharp[j] > sharp[best] {
				best = j
			}
		}
		pick := start
		if sharp[best] > startPrefer*sharp[start] {
			pick = best
		}
		if free(pick) {
			add(pick)
		} else if free(start) {
			add(start)
		}
	}

	// The rest where the picture differs most from the picked frames.
	if len(picked) == 0 {
		add(0)
	}
	novelty := make([]float64, n)
	update := func(lo, hi int) {
		for i := max(0, lo); i < min(n, hi); i++ {
			k, _ := slices.BinarySearch(picked, i+1) // picked[k-1] <= i < picked[k]
			nov := math.Inf(1)
			if k > 0 {
				nov = m.change(picked[k-1], i)
			}
			if k < len(picked) {
				nov = min(nov, m.change(picked[k], i))
			}
			novelty[i] = nov
		}
	}
	update(0, n)
	long := int(UnseenOver * fps) // frames: a gap longer than this would be unseen
	inLongGap := func(i int) bool {
		k, _ := slices.BinarySearch(picked, i+1)
		lo, hi := 0, n
		if k > 0 {
			lo = picked[k-1]
		}
		if k < len(picked) {
			hi = picked[k]
		}
		return hi-lo > long
	}
	for len(picked) < budget {
		// Stretches that would be unseen come first, so the budget isn't
		// spent on one fast move while a slow one goes unlooked at.
		best, bestLong := -1, false
		for i := range n {
			if novelty[i] < noveltyMin || !free(i) {
				continue
			}
			l := inLongGap(i)
			if best < 0 || l && !bestLong || l == bestLong && novelty[i] > novelty[best] {
				best, bestLong = i, l
			}
		}
		if best < 0 {
			break
		}
		// Move to a sharper frame nearby, but not one that has lost what made
		// this frame new (text not yet in), and not for a sharpness gain
		// that is only encoder noise.
		sharpest := best
		for j := max(0, best-snap); j <= min(n-1, best+snap); j++ {
			if free(j) && novelty[j] >= snapKeep*novelty[best] &&
				(sharp[j] > sharp[sharpest] || sharp[j] == sharp[sharpest] && abs(j-best) < abs(sharpest-best)) {
				sharpest = j
			}
		}
		pick := best
		if sharp[sharpest] > snapPrefer*sharp[best] {
			pick = sharpest
		}
		add(pick)
		// Frames between the neighbouring picks now have a new neighbour.
		k, _ := slices.BinarySearch(picked, pick)
		lo, hi := 0, n
		if k > 0 {
			lo = picked[k-1]
		}
		if k+1 < len(picked) {
			hi = picked[k+1]
		}
		update(lo, hi)
	}
	return picked
}

// change is how much frames i and j differ, for sampling: the mean picture
// distance, or the most any one 32x18 cell moved scaled so that localMin
// counts as noveltyMin (up to localCap times that), whichever is more. A
// small title appearing on a still ground barely moves the mean but moves its
// cells a lot. The cap keeps the mean in charge of ranking moving pictures,
// where some cell always moves a lot; past it, a hair of the cell change
// still counts, so a pick on text fading in lands where it is fully in.
func (m *Measure) change(i, j int) float64 {
	d, c := m.Dist(i, j), m.cellDist(i, j)
	return max(d, min(c/localMin, localCap)*noveltyMin) + c*1e-6
}

// cellDist is the largest difference of one cell of frames i and j at 32x18
// rgb (the mean over its three channels), 0..255.
func (m *Measure) cellDist(i, j int) float64 {
	i, j = m.clamp(i), m.clamp(j)
	a, b := m.rgb[i*rgbBytes:(i+1)*rgbBytes], m.rgb[j*rgbBytes:(j+1)*rgbBytes]
	most := 0
	for p := 0; p < rgbBytes; p += 3 {
		s := 0
		for c := p; c < p+3; c++ {
			s += abs(int(a[c]) - int(b[c]))
		}
		most = max(most, s)
	}
	return float64(most) / 3
}

// Unseen is a stretch of film longer than UnseenOver with no sampled frame,
// with the indexes of the scenes it overlaps.
type Unseen struct {
	From, To float64
	Scenes   []int
}

// UnseenStretches lists the gaps longer than UnseenOver between the sampled
// times (sorted seconds), from 0 to dur.
func UnseenStretches(times []float64, dur float64, scenes []Scene) []Unseen {
	edges := append(append([]float64{0}, times...), dur)
	var out []Unseen
	for i := 1; i < len(edges); i++ {
		from, to := edges[i-1], edges[i]
		if to-from <= UnseenOver+1e-9 {
			continue
		}
		u := Unseen{From: from, To: to, Scenes: []int{}}
		for _, s := range scenes {
			if s.Start < to-1e-6 && s.End > from+1e-6 {
				u.Scenes = append(u.Scenes, s.Index)
			}
		}
		out = append(out, u)
	}
	return out
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
