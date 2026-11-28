package analyze

import (
	"fmt"
	"math"
	"slices"
	"strconv"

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
// budget, and short states may go past it by shortOver of it (10%).
//
// Every scene start gets a frame first (or a sharper view of the same
// picture within SampleSnap), and every transition longer than a few frames
// one on the frame its evidence names (see Scene.Still), or in its middle.
// Then every short state the frames so far don't show
// gets one: a picture shown for ShortState seconds or less that rises and
// falls (a box or brackets flashing up for a few frames just before a cut),
// which the gap rule would otherwise keep from ever being picked; and so do
// the most changed states in the last lastSeconds before each scene change
// (a ring shrinking, a black frame, ended by the cut). Such a frame may sit
// ShortGap from another. The rest are picked one
// at a time where the picture differs most (rgb32x18 distance, the mean or
// the most any one cell moved, so small text appearing counts) from the
// picked frame before it, and from the one after it when there is one (the
// smaller of the two distances counts, so picks land mid-change rather than
// walking back from the end of a long move). A pick on a picture still
// changing locally (a title typing on) moves to where that stops, if within
// settleAhead; otherwise it moves to a clearly less blurred frame within
// SampleSnap seconds that still shows what was new. While any stretch longer
// than UnseenOver between picked frames still changes, the pick is made
// inside such a stretch first. Apart from short states, no two frames are
// closer than SampleGap. A frame that differs by less than noveltyMin from a
// neighbouring picked frame would show nothing new, so sampling stops early
// on films that hold still: a held picture is left unseen rather than
// sampled twice.
//
// Separately from unseen stretches (over UnseenOver with no frame, whatever
// happens in them), ChangingStretches marks where things kept arriving on
// screen between two sampled frames, so a state there was never sampled
// (see edges.go).
const (
	SampleRate = 0.9
	SampleMin  = 8
	SampleMax  = 120
	SampleGap  = 0.4  // seconds between any two sampled frames, at least
	SampleSnap = 0.25 // seconds either side searched for the sharpest frame
	// UnseenOver: a stretch longer than this with no sampled frame is unseen.
	UnseenOver = 2.0
	// ShortState: a picture shown this long or less (seconds) between two
	// changes is a short state, which gets a frame of its own. That frame may
	// sit as close as ShortGap to another.
	ShortState = 0.2
	ShortGap   = 0.1

	// A short state differs from the pictures either side in shortRise of
	// the 32x18 cells or more (a thin box around a fifth of the picture is
	// about 4%), and they differ from each other by at most shortFall of
	// that. Short states may take shortMost of the budget, and go past it by
	// shortOver of it.
	shortRise = 0.025
	shortFall = 0.5
	shortMost = 0.25
	shortOver = 0.1

	// The last lastSeconds before a scene change (before its transition
	// begins) get up to lastMost frames of their own, each on the frame
	// that differs most from the picked frames either side and from the
	// frame just before those lastSeconds, when that is
	// lastMin or more (change's scale: a small thing changing on a held
	// picture reaches 6) and lastOver times how far the whole picture moved
	// over the lastSeconds before (Dist: a shot that keeps moving up to the
	// cut has no state of its own there). They share the short states'
	// allowance.
	lastSeconds = 0.3
	lastMost    = 2
	lastMin     = 4.5
	lastOver    = 2.0

	// transitionMin: a transition this many frames long or more gets a frame
	// in its middle.
	transitionMin = 3

	// A pick on a picture changing locally moves to where the change stops
	// (the picture then holds settleHold seconds, or the scene ends), if
	// that is within settleAhead seconds.
	settleAhead = 1.5
	settleHold  = 0.3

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

// Detail returns, per analysed frame, the variance of the Laplacian of its
// grey picture (higher is sharper), and keeps its edge map (see edges.go)
// for ChangingStretches, and keeps the frames things arrive at (see
// arrivals) in arrivals.json. Both come from one decode: the frame at edgeW×edgeH
// above the same frame at sharpW×sharpH.
func (m *Measure) Detail(f store.Film) ([]float64, error) {
	out := make([]float64, m.Frames)
	m.edges = make([]float32, m.Frames*edgeCells)
	m.faint = make([]float32, m.Frames*edgeCells)
	vf := fmt.Sprintf("fps=%s,split[a][b];[a]scale=%d:%d[e];[b]scale=%d:%d,pad=%d:%d[s];[e][s]vstack",
		strconv.FormatFloat(m.FPS, 'f', -1, 64), edgeW, edgeH, sharpW, sharpH, edgeW, sharpH)
	err := ff.EachFrame(f.Video, vf, edgeW, edgeH+sharpH, 1, func(i int, g []byte) {
		if i >= m.Frames {
			return
		}
		s := make([]byte, sharpW*sharpH)
		for y := range sharpH {
			copy(s[y*sharpW:(y+1)*sharpW], g[(edgeH+y)*edgeW:])
		}
		out[i] = laplacianVariance(s, sharpW, sharpH)
		edgeMap(g[:edgeW*edgeH], m.edges[i*edgeCells:(i+1)*edgeCells], m.faint[i*edgeCells:(i+1)*edgeCells])
	})
	if err != nil {
		return out, err
	}
	// The moments things arrive, kept for the camera rows (see heldChange).
	m.arrived = []int{}
	shows := []int{}
	on, first, goes := m.arrivals(m.Scenes())
	leaving := []int{}
	for k := range on {
		if on[k] {
			m.arrived = append(m.arrived, k)
			shows = append(shows, first[k])
			if goes[k] {
				leaving = append(leaving, k)
			}
		}
	}
	stamp, err := f.StampFor(measureVersion)
	if err != nil {
		return out, err
	}
	return out, store.WriteJSON(f.Path(arrivalsFile), arrivalsRec{Stamp: stamp, Frames: m.arrived, Shows: shows, Leaving: leaving})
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
		// Only a sharper view of the same picture: text that has begun to
		// type on is a new picture, left to the frames picked for change.
		best := start
		for j := start + 1; j <= last; j++ {
			if sharp[j] > sharp[best] && m.change(start, j) < noveltyMin {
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

	if len(picked) == 0 {
		add(0)
	}

	shortGapF := int(math.Ceil(ShortGap*fps - 1e-9))
	nearPick := func(i int) bool {
		return slices.ContainsFunc(picked, func(p int) bool { return abs(i-p) < shortGapF })
	}
	// One frame inside every transition longer than a few frames, on what it
	// passes through (a plain ground, a blur, a blend); then on
	// the most changed state in the last lastSeconds before each scene
	// change; then a frame inside every short state the frames so far don't
	// show, most distinct first. These are short states all, up to shortMost
	// of the budget together. They may go past the budget by shortOver of
	// it; past that they take frames from the rest.
	maxShort := int(math.Ceil(shortMost * float64(budget)))
	shorts := 0
	for _, s := range scenes {
		start := m.clamp(int(math.Round(s.Start * fps)))
		if s.Kind == "" || s.Kind == KindCut || start-s.first < transitionMin {
			continue
		}
		// On the frame its evidence names (the plain ground, the peak blur,
		// the blend), else its middle.
		// A pick near it already (the scene start) moves it toward the
		// middle.
		mid := (s.first + start) / 2
		at := mid
		if s.at > s.first && s.at < start {
			at = s.at
		}
		for at != mid && nearPick(at) {
			at += (mid - at) / abs(mid-at)
		}
		if !nearPick(at) {
			add(at)
			shorts++
		}
	}
	lastF := int(math.Round(lastSeconds * fps))
	for _, s := range scenes[min(1, len(scenes)):] {
		end := s.first // the change begins here
		if s.Kind == KindCut || s.Kind == "" {
			end = m.clamp(int(math.Round(s.Start * fps)))
		}
		from := max(1, end-lastF)
		least := max(lastMin, lastOver*m.Dist(from-1-lastF, from-1))
		for range lastMost {
			if shorts == maxShort {
				break
			}
			// The frame that differs most from the picked frames either
			// side of it, and from the picture as the stretch began (so
			// something changed in it).
			best, bestD := -1, least
			for j := from; j < end; j++ {
				if nearPick(j) {
					continue
				}
				k, _ := slices.BinarySearch(picked, j)
				d := m.change(from-1, j)
				if k > 0 {
					d = min(d, m.change(picked[k-1], j))
				}
				if k < len(picked) {
					d = min(d, m.change(picked[k], j))
				}
				if d >= bestD {
					best, bestD = j, d
				}
			}
			if best < 0 {
				break
			}
			add(best)
			shorts++
		}
	}
	for _, spike := range m.shortStates() {
		if shorts == maxShort {
			break
		}
		for _, i := range spike {
			if !nearPick(i) && m.novel(picked, i) {
				add(i)
				shorts++
				break
			}
		}
	}
	limit := budget + min(shorts, int(math.Ceil(shortOver*float64(budget))))

	// The rest where the picture differs most from the picked frames.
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
	addPick := func(pick int) {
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
	// lastOf is the last frame of the scene frame i is in.
	starts := make([]int, 0, len(scenes))
	for _, s := range scenes[min(1, len(scenes)):] {
		starts = append(starts, m.clamp(int(math.Round(s.Start*fps))))
	}
	lastOf := func(i int) int {
		k, _ := slices.BinarySearch(starts, i+1)
		if k < len(starts) {
			return starts[k] - 1
		}
		return n - 1
	}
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
	for len(picked) < limit {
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
		// A pick on a picture still building locally (a title typing on)
		// moves to where the build stops. When a frame near there is picked
		// already, the build is shown and this frame is passed over, unless
		// a stretch would go unseen without it; then it goes as near the end
		// as the gap allows.
		if end := m.buildEnd(best, lastOf(best)); end != best {
			if !free(end) && !bestLong {
				novelty[best] = 0
				continue
			}
			pick := best
			for j := end; j > best; j-- {
				if free(j) {
					pick = j
					break
				}
			}
			addPick(pick)
			continue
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
		addPick(pick)
	}
	return picked
}

// buildEnd returns where a picture still changing locally at frame i (text
// typing on, small things arriving, while the rest holds) stops changing:
// the first frame that then holds for settleHold, or the scene's last frame
// (last) if it is still changing there. That is i itself when the picture
// already holds at i, when a big move comes first, or when the change goes
// on past settleAhead.
func (m *Measure) buildEnd(i, last int) int {
	ahead := int(math.Round(settleAhead * m.FPS))
	hold := max(1, int(math.Round(settleHold*m.FPS)))
	held := func(j int) bool {
		for k := j + 1; k <= min(last, j+hold); k++ {
			if m.cellDist(j, k) >= localMin {
				return false
			}
		}
		return true
	}
	if i >= last || held(i) {
		return i
	}
	for j := i + 1; j <= min(last, i+ahead); j++ {
		if m.Dist(j-1, j) >= noveltyMin {
			return i // a big move, not a build
		}
		if j == last || held(j) {
			return j
		}
	}
	return i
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

// cellCover is the share of 32x18 cells whose colour (the mean over its
// three channels) differs by more than localMin between frames i and j.
func (m *Measure) cellCover(i, j int) float64 {
	i, j = m.clamp(i), m.clamp(j)
	a, b := m.rgb[i*rgbBytes:(i+1)*rgbBytes], m.rgb[j*rgbBytes:(j+1)*rgbBytes]
	moved := 0
	for p := 0; p < rgbBytes; p += 3 {
		s := 0
		for c := p; c < p+3; c++ {
			s += abs(int(a[c]) - int(b[c]))
		}
		if float64(s) > 3*localMin {
			moved++
		}
	}
	return float64(moved) / (rgbBytes / 3)
}

// shortStates finds the pictures shown for ShortState seconds or less that
// rise and fall: a frame i differs (by shortRise of its cells, or more) from
// a frame p just before it and a frame q just after, q-p-1 frames at most
// ShortState long, while p and q differ by at most shortFall of that (so the
// picture comes back, or goes on to something no more different, rather
// than moving on, as in a pan, where p and q differ most). Each spike is
// the run of such frames; it lists them most distinct first, and the
// spikes come most distinct first.
func (m *Measure) shortStates() [][]int {
	n := m.Frames
	long := max(1, int(math.Round(ShortState*m.FPS)))
	score := make([]float64, n)
	for i := 1; i < n-1; i++ {
		for p := max(0, i-long); p < i; p++ {
			rise := m.cellCover(p, i)
			if rise < shortRise || rise <= score[i] {
				continue
			}
			for q := i + 1; q < min(n, p+long+2); q++ {
				s := min(rise, m.cellCover(i, q))
				if s >= shortRise && s > score[i] && m.cellCover(p, q) <= shortFall*s {
					score[i] = s
				}
			}
		}
	}
	var spikes [][]int
	for i := 0; i < n; i++ {
		if score[i] == 0 {
			continue
		}
		var spike []int
		for ; i < n && score[i] > 0; i++ {
			spike = append(spike, i)
		}
		slices.SortStableFunc(spike, func(a, b int) int { return cmpDesc(score[a], score[b]) })
		spikes = append(spikes, spike)
	}
	slices.SortStableFunc(spikes, func(a, b []int) int { return cmpDesc(score[a[0]], score[b[0]]) })
	return spikes
}

func cmpDesc(a, b float64) int {
	switch {
	case a > b:
		return -1
	case a < b:
		return 1
	}
	return 0
}

// novel says whether frame i shows something the picked frames (sorted)
// either side of it don't: it differs by noveltyMin or more from both.
func (m *Measure) novel(picked []int, i int) bool {
	k, _ := slices.BinarySearch(picked, i)
	if k > 0 && m.change(picked[k-1], i) < noveltyMin {
		return false
	}
	if k < len(picked) && m.change(picked[k], i) < noveltyMin {
		return false
	}
	return true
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
