package analyze

import (
	"math"
	"slices"
	"sort"
)

// Thresholds for scene detection, all in one place. Pixel values run 0..255;
// "whole" and "blocks" are luma at 160x90, "dist" is rgb at 32x18. Hard-cut
// and soft-boundary values are posts.design's breakdown kit (analyse.py, MIT);
// the rest are ours.
const (
	// Hard cuts (kit): a one-diff spike against the 3 diffs each side...
	spikeMin    = 12.0 // whole[i] must exceed this
	spikeFactor = 2.5  // ...and spikeFactor*median(neighbours)+spikeAdd
	spikeAdd    = 4.0
	// ...or a spike in block means against the 4 diffs each side.
	blockMin   = 4.0 // blocks[i] must exceed this
	blockRatio = 3.0 // blocks[i]/(median(neighbours)+1) must exceed this
	// A new hard cut within this many diffs of the last one is the same cut.
	hardGapDiffs = 2

	// Overlay is not a cut (ours): a cut changes most of the frame. A title
	// popping on moves a strip of blocks a lot; a cut moves most blocks.
	// coverLevel is how far a 5x5 block mean must move to count, coverMin the
	// share of blocks that must move. Measured: a big title over a moving
	// shot covers 0.22; Stampede's cut between two dark pictures (wireframe
	// globe to render, 17.71 s) 0.48; its other cuts and whip frames
	// 0.5-0.94. At level 20 that dark cut fell to 0.36, so keep it low.
	coverLevel = 10.0
	coverMin   = 0.4

	// Soft boundaries (kit): pictures k frames either side differ, while each
	// side holds still. score = across - softWithin*within.
	softK        = 8
	softWithin   = 1.5
	softMin      = 18.0 // score must exceed this, on the dist scale
	softNearHard = 0.3  // seconds: a soft peak this close to a hard cut is that cut

	// Motion bursts (ours): whips, light streaks, morphs and push-ins that
	// land on a new picture. A burst is a run of smoothed whole above the
	// local level (see burstLevels), at least burstMinDiffs long and at most
	// burstMaxSeconds,
	// whose pictures burstLook seconds before and after it differ by more
	// than burstDist. Looking a little outside the run compares settled
	// pictures, not the blurred ends of the move; further out would reach
	// across a neighbouring cut. Measured on Stampede (look 0.15 s): the
	// light-streak whip 41, the push-in to a new picture at 15.25 s 24, a
	// slow turn of the same globe at 11 s 16, a logo appearing 9.
	// A burst has settled where the change falls to the usual motion of the
	// shot either side, whichever moves more (see bursts). A burst starting
	// less than foldSeconds after the last one settled continues it.
	burstFloor      = 4.0
	burstFactor     = 2.5
	burstContext    = 1.0  // seconds each side
	burstGap        = 0.25 // seconds each side left out of the context
	burstMinDiffs   = 3
	burstMaxSeconds = 1.5
	burstLook       = 0.15
	burstDist       = 18.0 // same scale as softMin

	// A transition's boundary is where the new picture settles: the first
	// frame after the change whose change to the next frame (whole) is calm.
	// Calm is below settleFrac of the transition's own rate of change (a
	// dissolve changes slowly, so an absolute level would settle mid-fade),
	// but never above the burst threshold nor below settleCalm. It is looked
	// for within settleSeconds of the soft score's peak; a transition that
	// never calms (into a moving shot) settles softK/2 frames after the peak.
	settleFrac    = 0.5
	settleCalm    = 1.0
	settleSeconds = 1.0

	// Going blank (ours): the picture leaving for a plain frame (black, or
	// any one colour) held at least blankHold seconds is a scene change,
	// however little was on screen before; a cut and a coverage test miss
	// the last small logo vanishing into black. A frame is plain when no
	// 32x18 rgb value is more than blankDev from the frame's mean. Measured
	// on Stampede: black frames 0, a lone thin ring on black 69, every other
	// picture 42 or more. The change opens with a cut when the frame before
	// was clearly not plain (over blankCut), else it was a fade.
	blankDev  = 12.0
	blankCut  = 2 * blankDev
	blankHold = 0.5

	// Merging and folding (ours, from the spec).
	mergeSeconds = 0.75 // boundaries closer than this are one change
	foldSeconds  = 0.5  // a scene shorter than this folds into the next
	// After merging, a boundary whose pictures either side (nearDelta frames
	// out) differ by less than nearIdentical is no change at all: a flash,
	// or a glitch that came back.
	nearIdentical = 10.0
	nearDelta     = 1
)

// Opening kinds, as in posts.design's get_video_scenes.
const (
	OpensStart      = "start"
	OpensCut        = "cut"
	OpensTransition = "transition"
)

// Scene is one stretch of the film between two boundaries.
type Scene struct {
	Index     int
	Start     float64
	End       float64
	OpensWith string
}

// boundary is the first frame of a new picture.
type boundary struct {
	frame int
	hard  bool
	first int  // first frame of the change (= frame for a cut); after merging, of the earliest merged change
	last  int  // latest frame of every boundary merged into this one
	blank bool // the picture goes blank: kept even though little changes
}

// Scenes finds the film's scenes.
func (m *Measure) Scenes() []Scene {
	fps := m.FPS
	var bs []boundary
	for _, i := range m.hardCuts() {
		bs = append(bs, boundary{frame: i + 1, hard: true, first: i + 1, last: i + 1})
	}
	bursts := m.bursts()
	// A soft boundary inside a burst, before it lands, is part of it.
	for _, s := range m.softBoundaries(frames(bs)) {
		if !slices.ContainsFunc(bursts, func(b boundary) bool { return s.frame >= b.first && s.frame < b.frame }) {
			bs = append(bs, s)
		}
	}
	bs = append(bs, bursts...)
	bs = append(bs, m.blanks()...)
	sort.SliceStable(bs, func(a, b int) bool { return bs[a].frame < bs[b].frame })

	bs = merge(bs, int(math.Round(mergeSeconds*fps)))
	// The picture before the (merged) change against the one after it. A
	// small thing vanishing into blank differs little, but is a change.
	bs = slices.DeleteFunc(bs, func(b boundary) bool {
		return b.frame <= 0 || b.frame >= m.Frames ||
			!b.blank && m.Dist(b.first-1-nearDelta, b.last+nearDelta) < nearIdentical
	})
	return m.fold(bs)
}

// hardCuts returns diff indexes of hard cuts (the kit's test plus coverage).
func (m *Measure) hardCuts() []int {
	w, bl := m.Whole, m.Blocks
	var hard []int
	for i := range w {
		nb := append(slices.Clone(w[max(0, i-3):i]), w[i+1:min(len(w), i+4)]...)
		nbb := append(slices.Clone(bl[max(0, i-4):i]), bl[i+1:min(len(bl), i+5)]...)
		spike := len(nb) > 0 && w[i] > spikeMin && w[i] > spikeFactor*median(nb)+spikeAdd
		block := len(nbb) > 0 && bl[i] > blockMin && bl[i]/(median(nbb)+1) > blockRatio
		if (spike || block) && m.Cover[i] >= coverMin && !(len(hard) > 0 && i-hard[len(hard)-1] <= hardGapDiffs) {
			hard = append(hard, i)
		}
	}
	return hard
}

// softBoundaries returns the kit's soft boundaries, placed where they
// settle: peaks where the pictures softK frames either side differ while
// each side holds still.
func (m *Measure) softBoundaries(hardFrames []int) []boundary {
	n, k, fps := m.Frames, softK, m.FPS
	if n <= 2*k {
		return nil
	}
	score := make([]float64, n)
	for i := range score {
		across := m.Dist(i-k, i+k)
		within := 0.5 * (m.Dist(i-k, i-k/2) + m.Dist(i+k/2, i+k))
		score[i] = across - softWithin*within
	}
	var out []boundary
	for i := k; i < n-k; i++ {
		if score[i] <= softMin || score[i] != slices.Max(score[i-k:i+k+1]) {
			continue
		}
		near := false
		for _, h := range hardFrames {
			if math.Abs(float64(i-h)) <= softNearHard*fps {
				near = true
			}
		}
		if !near {
			f := m.settle(i, int(settleSeconds*fps))
			out = append(out, boundary{frame: f, first: i - k + 1, last: f})
		}
	}
	return out
}

// bursts returns motion bursts that land on a new picture, placed at the
// frame where they settle.
func (m *Measure) bursts() []boundary {
	fps := m.FPS
	sm := smooth(m.Whole)
	thr := m.burstLevels()
	maxLen := int(burstMaxSeconds * fps)
	look := max(1, int(math.Round(burstLook*fps)))
	ctx := int(math.Round(burstContext * fps))
	span := int(math.Round(settleSeconds * fps))
	chain := int(math.Round(foldSeconds * fps))
	var out []boundary
	for a := 0; a < len(sm); a++ {
		if sm[a] <= thr[a] {
			continue
		}
		b := a
		for b+1 < len(sm) && sm[b+1] > thr[b+1] {
			b++
		}
		if b-a+1 >= burstMinDiffs && b-a+1 <= maxLen && m.Dist(a-look, b+1+look) > burstDist {
			// A long move raises its own local level, so the run can end
			// while the picture still drifts in. It has settled where the
			// change falls back to the usual motion of the shots either
			// side: the second before the burst, or the second after it,
			// whichever moves more. A whip that lands on a camera move has
			// settled when the move is all that is left, not when the move
			// slows to the stillness of the shot it left.
			calm := thr[a]
			if pre := m.Whole[max(0, a-ctx):a]; len(pre) > 0 {
				calm = max(burstFloor, burstFactor*median(pre))
			}
			if post := m.Whole[min(len(sm), b+1):min(len(sm), b+1+ctx)]; len(post) > 0 {
				calm = max(calm, burstFactor*median(post))
			}
			// The smoothed run spills a frame past the move; walk the
			// change itself from the last diff that is part of the burst.
			w := m.Whole
			last := b
			for last > a && w[last] <= thr[last] {
				last--
			}
			f := last + 1
			for f < len(w) && f <= b+span && w[f] > calm {
				f++
			}
			// A burst that starts before the last one's picture has held
			// foldSeconds continues it: one transition, landing here.
			if k := len(out) - 1; k >= 0 && a+1-out[k].frame < chain {
				out[k].frame, out[k].last = f, f
			} else {
				out = append(out, boundary{frame: f, first: a + 1, last: f})
			}
		}
		a = b
	}
	return out
}

// blanks returns the frames where the picture goes blank and stays blank
// for at least blankHold.
func (m *Measure) blanks() []boundary {
	hold := int(math.Round(blankHold * m.FPS))
	dev := make([]float64, m.Frames)
	for i := range dev {
		dev[i] = m.spread(i)
	}
	var out []boundary
	for f := 1; f < m.Frames; f++ {
		if dev[f] > blankDev || dev[f-1] <= blankDev {
			continue
		}
		end := f
		for end < m.Frames && dev[end] <= blankDev {
			end++
		}
		if end-f >= hold {
			out = append(out, boundary{frame: f, hard: dev[f-1] > blankCut, first: f, last: f, blank: true})
		}
		f = end
	}
	return out
}

// spread is how far frame i's most distant 32x18 rgb value lies from the
// frame's mean in its channel: 0 for a plain frame.
func (m *Measure) spread(i int) float64 {
	px := m.rgb[i*rgbBytes : (i+1)*rgbBytes]
	var mean [3]float64
	for p, v := range px {
		mean[p%3] += float64(v)
	}
	for c := range mean {
		mean[c] /= rgbBytes / 3
	}
	d := 0.0
	for p, v := range px {
		d = max(d, math.Abs(float64(v)-mean[p%3]))
	}
	return d
}

// burstLevels is, per diff, the level the smoothed change must exceed to be
// part of a burst: max(burstFloor, burstFactor*median of whole within
// burstContext each side, leaving out burstGap each side so the burst itself
// doesn't raise its own bar). A film that never stops moving gets a high
// bar, so only a move much faster than its usual motion counts.
func (m *Measure) burstLevels() []float64 {
	if m.levels != nil {
		return m.levels
	}
	w := m.Whole
	ctx := int(math.Round(burstContext * m.FPS))
	gap := int(math.Round(burstGap * m.FPS))
	m.levels = make([]float64, len(w))
	for i := range w {
		around := append(slices.Clone(w[max(0, i-ctx):max(0, i-gap)]), w[min(len(w), i+gap+1):min(len(w), i+ctx+1)]...)
		m.levels[i] = burstFloor
		if len(around) > 0 {
			m.levels[i] = max(burstFloor, burstFactor*median(around))
		}
	}
	return m.levels
}

// settle returns the frame where the transition peaking at frame peak
// settles: the first frame within span frames whose diff is calm.
func (m *Measure) settle(peak, span int) int {
	w := m.Whole
	lo, hi := max(0, peak-softK/2), min(len(w)-1, peak+softK/2)
	level := median(w[lo : hi+1])
	thr := max(settleCalm, min(m.burstLevels()[min(peak, len(w)-1)], settleFrac*level))
	for j := peak; j <= min(peak+span, len(w)-1); j++ {
		if w[j] <= thr {
			return j
		}
	}
	return min(peak+softK/2, m.Frames-1)
}

// merge joins boundaries closer than gap frames to the last kept one. A hard
// cut beats a transition; among transitions the later (settled) one wins;
// among hard cuts the earlier one does.
func merge(bs []boundary, gap int) []boundary {
	var out []boundary
	for _, b := range bs {
		if len(out) == 0 || b.frame-out[len(out)-1].frame >= gap {
			out = append(out, b)
			continue
		}
		k := &out[len(out)-1]
		first, last := min(k.first, b.first), max(k.last, b.last)
		if b.hard != k.hard && b.hard || !b.hard && !k.hard {
			*k = b
		}
		k.first, k.last = first, last
	}
	return out
}

// fold turns boundaries into scenes, folding scenes shorter than
// foldSeconds into the next one (the last one into the previous).
func (m *Measure) fold(bs []boundary) []Scene {
	fps := m.FPS
	n := m.Frames
	minLen := int(math.Round(foldSeconds * fps))
	for changed := true; changed; {
		changed = false
		starts := append([]int{0}, frames(bs)...)
	scan:
		for i, s := range starts {
			end := n
			if i+1 < len(starts) {
				end = starts[i+1]
			}
			if end-s >= minLen {
				continue
			}
			switch {
			case i+1 < len(starts): // drop this scene's end boundary
				bs = slices.Delete(bs, i, i+1)
			case i > 0: // last scene: drop its start boundary
				bs = slices.Delete(bs, i-1, i)
			default:
				continue
			}
			changed = true
			break scan
		}
	}
	var out []Scene
	start, opens := 0, OpensStart
	for i := 0; i <= len(bs); i++ {
		end := n
		if i < len(bs) {
			end = bs[i].frame
		}
		out = append(out, Scene{Index: len(out) + 1, Start: float64(start) / fps, End: float64(end) / fps, OpensWith: opens})
		if i < len(bs) {
			start, opens = bs[i].frame, OpensTransition
			if bs[i].hard {
				opens = OpensCut
			}
		}
	}
	return out
}

func frames(bs []boundary) []int {
	out := make([]int, len(bs))
	for i, b := range bs {
		out[i] = b.frame
	}
	return out
}

// smooth is a 3-tap moving mean.
func smooth(x []float64) []float64 {
	out := make([]float64, len(x))
	for i := range x {
		lo, hi := max(0, i-1), min(len(x)-1, i+1)
		s := 0.0
		for j := lo; j <= hi; j++ {
			s += x[j]
		}
		out[i] = s / float64(hi-lo+1)
	}
	return out
}

// median as numpy computes it: the mean of the middle two for an even count.
func median(x []float64) float64 {
	s := slices.Clone(x)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// argmax is the index of the first largest value.
func argmax(x []float64) int {
	best := 0
	for i, v := range x {
		if v > x[best] {
			best = i
		}
	}
	return best
}
