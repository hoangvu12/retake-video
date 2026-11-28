package analyze

import (
	"fmt"
	"math"
	"os"
	"slices"
	"sort"

	"github.com/hoangvu12/retake-video/internal/store"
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
	// A dip (ours): the picture fades to a plain ground and a new picture
	// comes out of it within dipSeconds of the ground starting. The ground
	// is not a scene and going to it is not going blank: the dip is one
	// transition, where the new picture settles (Timeless at 4.5 s, 12.6 s).
	dipSeconds = 1.0

	// Camera moves are not scene changes (ours). A burst or soft boundary is
	// dropped when the picture after it is the picture before it, moved: the
	// camera's global motion (a scale about the centre and a shift, found
	// frame by frame and chained) explains every frame's change, leaving no
	// step more than moveStep, and carries the before picture onto the after
	// one so that, where they still overlap (at least moveOverlap of the
	// frame), what is left of their difference is at most moveShare of it
	// and at most moveDist. All on 32x18 frames softened by a [1 2 1] blur.
	// Measured on Timeless, one drift over a wall of type specimens: its pans
	// and push-ins leave steps of at most 2.6 and 0.08-0.2 of the change; the
	// pan fixture's hard-edged cards steps of 4.6 and up to 0.38. Kept:
	// Codex's pull-back whose phone screen swaps mid-move leaves a 6.2 step;
	// its UI changes, scroll and Stampede's push-in onto a new picture leave
	// 0.4 or more. A plain frame between them makes it a dip, never a move.
	// A frame's step is searched within moveStepX x moveStepY px and
	// moveStepScale of scale. The after picture is taken where the frame's
	// change falls to burstFloor, at most moveFollow seconds past the
	// candidate's own window.
	moveFollow    = 1.0
	moveStep      = 5.0
	moveDist      = 15.0
	moveShare     = 0.4
	moveOverlap   = 0.3
	moveStepX     = 6
	moveStepY     = 4
	moveStepScale = 0.08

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

// Transition kinds: how a scene after the first comes in (see
// transitions.go for the evidence each needs).
const (
	KindCut       = "cut"       // one frame to the next, also inside a move
	KindDissolve  = "dissolve"  // through a plain ground (or fading to one)
	KindCrossfade = "crossfade" // a double image: one picture fading into the next
	KindWhip      = "whip"      // a move with strong directional motion blur
	KindPush      = "push"      // the picture scales up, carried through: a push-in
	KindPull      = "pull"      // the picture scales down, carried through: a pull-back
	KindSlide     = "slide"     // the picture moves one way, carried through, unblurred
	KindScale     = "scale"     // part of the frame changes scale while the rest does not
	KindChange    = "change"    // none of these is well supported
)

// Scene is one stretch of the film between two boundaries.
type Scene struct {
	Index     int
	Start     float64
	End       float64
	OpensWith string
	// Kind is how the scene comes in (a Kind* value; empty for the first
	// scene), over From to To seconds: To is Start, where the new picture
	// has settled; From is where the change began (Start for a cut).
	Kind     string
	From, To float64
	// Confidence (0..1) is how well the measurements support Kind, and
	// Evidence says what they show.
	Confidence float64
	Evidence   string
	// Still is the time of the frame the evidence names, as its still is
	// labelled (the plain ground of a dissolve, the peak blur of a whip, the
	// blend of a crossfade; the middle of a move); 0 for a cut.
	Still float64
	// first is the analysis frame where the change began.
	first int
	// at is the analysis frame of Still, -1 for none.
	at int
	// cam is the camera move the change measured (a push, pull, slide or
	// whip, part of the frame scaling, or the move a cut sits inside), over
	// frames that end the scene before and, for a cut inside a move, may
	// run on into this one.
	cam camSpan
}

// boundary is the first frame of a new picture.
type boundary struct {
	frame int
	hard  bool
	first int  // first frame of the change (= frame for a cut); after merging, of the earliest merged change
	last  int  // latest frame of every boundary merged into this one
	blank bool // the picture goes blank: kept even though little changes
	dip   bool // the change passes through a plain ground
}

// Scenes finds the film's scenes: from scenes.json while it stands (the same
// measurements, by the same build of the program), else by finding them and
// keeping them there. Finding them takes seconds on a long film, and every
// command that names a scene needs them.
func (m *Measure) Scenes() []Scene {
	if m.scenes != nil {
		return slices.Clone(m.scenes)
	}
	stamp, keep := m.scenesStamp()
	if keep {
		var rec scenesRec
		if ok, _ := store.ReadStamped(m.film.Path(scenesFile), stamp, &rec); ok && rec.Scenes != nil {
			m.scenes = make([]Scene, len(rec.Scenes))
			for i, s := range rec.Scenes {
				m.scenes[i] = s.scene()
			}
			return slices.Clone(m.scenes)
		}
	}
	m.scenes = m.findScenes()
	if keep {
		rec := scenesRec{Stamp: stamp, Scenes: make([]sceneRec, len(m.scenes))}
		for i, s := range m.scenes {
			rec.Scenes[i] = recOf(s)
		}
		store.WriteJSON(m.film.Path(scenesFile), rec) // a cache: a failed write only costs time
	}
	return slices.Clone(m.scenes)
}

// scenesFile caches the scenes found (see Scenes).
const scenesFile = "scenes.json"

// scenesRec is scenes.json: the scenes found, unexported fields included,
// stamped with the measurements' stamp and the program's build.
type scenesRec struct {
	store.Stamp
	Scenes []sceneRec `json:"scenes"`
}

type sceneRec struct {
	Index      int     `json:"index"`
	Start      float64 `json:"start"`
	End        float64 `json:"end"`
	OpensWith  string  `json:"opensWith"`
	Kind       string  `json:"kind"`
	From       float64 `json:"from"`
	To         float64 `json:"to"`
	Confidence float64 `json:"confidence"`
	Evidence   string  `json:"evidence"`
	Still      float64 `json:"still"`
	First      int     `json:"first"`
	At         int     `json:"at"`
	CamMove    string  `json:"camMove"`
	CamA       int     `json:"camA"`
	CamE       int     `json:"camE"`
	CamSkip    int     `json:"camSkip"`
	CamNote    string  `json:"camNote"`
	CamFactor  float64 `json:"camFactor"`
	CamAmount  float64 `json:"camAmount"`
}

func recOf(s Scene) sceneRec {
	return sceneRec{s.Index, s.Start, s.End, s.OpensWith, s.Kind, s.From, s.To, s.Confidence, s.Evidence, s.Still,
		s.first, s.at, s.cam.move, s.cam.a, s.cam.e, s.cam.skip, s.cam.note, s.cam.factor, s.cam.amount}
}

func (r sceneRec) scene() Scene {
	return Scene{Index: r.Index, Start: r.Start, End: r.End, OpensWith: r.OpensWith, Kind: r.Kind, From: r.From, To: r.To,
		Confidence: r.Confidence, Evidence: r.Evidence, Still: r.Still, first: r.First, at: r.At,
		cam: camSpan{move: r.CamMove, a: r.CamA, e: r.CamE, skip: r.CamSkip, note: r.CamNote, factor: r.CamFactor, amount: r.CamAmount}}
}

// scenesStamp is the stamp scenes.json carries: the measurements' own, with
// the program's build (its size and time) added to the source, so a new
// build finds the scenes afresh. keep is false when the measurements came
// from no film folder or the program can't be read.
func (m *Measure) scenesStamp() (store.Stamp, bool) {
	if m.film.Dir == "" || m.Stamp.Source == "" {
		return store.Stamp{}, false
	}
	exe, err := os.Executable()
	if err != nil {
		return store.Stamp{}, false
	}
	st, err := os.Stat(exe)
	if err != nil {
		return store.Stamp{}, false
	}
	return store.Stamp{Version: m.Stamp.Version, Source: fmt.Sprintf("%s|%d-%d", m.Stamp.Source, st.Size(), st.ModTime().UnixNano())}, true
}

// findScenes finds the film's scenes from its measurements.
func (m *Measure) findScenes() []Scene {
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
	bs = m.dips(bs)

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
		if !near && !m.moved(i-k, i+k) {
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
			if m.moved(a-look, f+look) {
				a = b
				continue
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
		if end-f >= hold && !m.dip(f) {
			out = append(out, boundary{frame: f, hard: dev[f-1] > blankCut, first: f, last: f, blank: true})
		}
		f = end
	}
	return out
}

// plain says whether frame i is one plain colour (see blankDev).
func (m *Measure) plain(i int) bool { return m.spread(m.clamp(i)) <= blankDev }

// dip says whether frame f lies on a plain ground that a new picture comes
// out of within dipSeconds of the ground starting.
func (m *Measure) dip(f int) bool {
	if f <= 0 || f >= m.Frames || !m.plain(f) {
		return false
	}
	s, e := f, f
	for s > 0 && m.plain(s-1) {
		s--
	}
	for e < m.Frames && m.plain(e) {
		e++
	}
	return e < m.Frames && float64(e-s) <= dipSeconds*m.FPS
}

// dips drops transitions that land on a dip's ground: the transition out of
// the ground follows, and takes their start as its own, so the dip is one
// change from the picture before it to the one after.
func (m *Measure) dips(bs []boundary) []boundary {
	var out []boundary
	carry := -1
	for _, b := range bs {
		if carry >= 0 {
			b.first = min(b.first, carry)
			b.dip = true
			carry = -1
		}
		if !b.hard && !b.blank && m.dip(b.frame) {
			carry = b.first
			continue
		}
		out = append(out, b)
	}
	return out
}

// xform maps a pixel of one frame (from the frame's centre, in 32x18 px) to
// where it was in an earlier frame: p -> s*p + (dx, dy).
type xform struct{ s, dx, dy float64 }

// then is t followed by u: first map by u, then by t.
func (t xform) then(u xform) xform {
	return xform{t.s * u.s, t.s*u.dx + t.dx, t.s*u.dy + t.dy}
}

// moved says whether the picture at frame j is the picture at frame i
// carried there by a camera move (see moveDist).
func (m *Measure) moved(i, j int) bool {
	i, j = m.clamp(i), m.clamp(j)
	if j <= i {
		return false
	}
	// Judge the move where it stops: a move that runs on may still turn
	// into a new picture (a cube turning away from the shot it zoomed out of).
	for limit := j + int(math.Round(moveFollow*m.FPS)); j < min(limit, m.Frames-1) && m.Whole[j] > burstFloor; j++ {
	}
	for f := i; f <= j; f++ {
		if m.plain(f) {
			return false
		}
	}
	luma := make([][]float64, j-i+1)
	for f := range luma {
		luma[f] = m.channels(i+f, true)
	}
	t := xform{1, 0, 0}
	for f := 0; f < len(luma)-1; f++ {
		step, _ := search(luma[f], luma[f+1], xform{1, 0, 0}, moveStepScale, moveStepX, moveStepY, 1, 1, 0.5)
		step, d := search(luma[f], luma[f+1], step, moveStepScale/4, 1, 1, 0.25, 1, 0.5)
		if d > moveStep {
			return false // a change the move does not explain: a cut inside it
		}
		t = t.then(step)
	}
	a, b := m.channels(i, false), m.channels(j, false)
	_, d := search(a, b, t, moveStepScale/2, 1.5, 1.5, 0.25, 3, moveOverlap)
	return d <= moveDist && d <= moveShare*warpDist(a, b, xform{1, 0, 0}, 3, 0)
}

// channels is frame i at 32x18 as floats, rgb or (when luma is set) luma,
// softened by a [1 2 1] blur each way: at this size a sharp edge moved by
// a fraction of a pixel otherwise differs as much as a new picture.
func (m *Measure) channels(i int, luma bool) []float64 {
	px := m.rgb[i*rgbBytes : (i+1)*rgbBytes]
	ch := 3
	var out []float64
	if luma {
		ch = 1
		out = make([]float64, rgbW*rgbH)
		for p := range out {
			out[p] = 0.299*float64(px[3*p]) + 0.587*float64(px[3*p+1]) + 0.114*float64(px[3*p+2])
		}
	} else {
		out = make([]float64, len(px))
		for p, v := range px {
			out[p] = float64(v)
		}
	}
	return blur(out, ch)
}

// blur is a [1 2 1] blur each way over a 32x18 frame of ch channels, the
// edges repeated.
func blur(x []float64, ch int) []float64 {
	at := func(v []float64, xx, yy, c int) float64 {
		xx, yy = max(0, min(rgbW-1, xx)), max(0, min(rgbH-1, yy))
		return v[(yy*rgbW+xx)*ch+c]
	}
	tmp, out := make([]float64, len(x)), make([]float64, len(x))
	for y := 0; y < rgbH; y++ {
		for xx := 0; xx < rgbW; xx++ {
			for c := 0; c < ch; c++ {
				tmp[(y*rgbW+xx)*ch+c] = (at(x, xx-1, y, c) + 2*at(x, xx, y, c) + at(x, xx+1, y, c)) / 4
			}
		}
	}
	for y := 0; y < rgbH; y++ {
		for xx := 0; xx < rgbW; xx++ {
			for c := 0; c < ch; c++ {
				out[(y*rgbW+xx)*ch+c] = (at(tmp, xx, y-1, c) + 2*at(tmp, xx, y, c) + at(tmp, xx, y+1, c)) / 4
			}
		}
	}
	return out
}

// search finds the xform near c (scale within c.s*(1±rs), shift within ±rx,
// ±ry in steps of step) that best carries a onto b, frames of ch channels,
// among those keeping at least minOverlap of b inside a. It returns the
// xform and its distance, +Inf when none overlaps enough.
func search(a, b []float64, c xform, rs, rx, ry, step float64, ch int, minOverlap float64) (xform, float64) {
	best, bt := math.Inf(1), c
	for ks := -2; ks <= 2; ks++ {
		s := c.s * (1 + rs*float64(ks)/2)
		for dx := c.dx - rx; dx <= c.dx+rx+1e-9; dx += step {
			for dy := c.dy - ry; dy <= c.dy+ry+1e-9; dy += step {
				t := xform{s, dx, dy}
				if d := warpDist(a, b, t, ch, minOverlap); d < best {
					best, bt = d, t
				}
			}
		}
	}
	return bt, best
}

// warpDist is the mean |b(p) - a(t(p))| over the pixels p of b that t keeps
// inside a (bilinear), or +Inf when they are under minOverlap of b.
func warpDist(a, b []float64, t xform, ch int, minOverlap float64) float64 {
	const w, h = rgbW, rgbH
	sum, n := 0.0, 0
	for y := 0; y < h; y++ {
		ay := (float64(y)+0.5-h/2)*t.s + h/2 + t.dy - 0.5
		if ay < 0 || ay > h-1 {
			continue
		}
		y0 := int(ay)
		y1, fy := min(y0+1, h-1), ay-float64(y0)
		for x := 0; x < w; x++ {
			ax := (float64(x)+0.5-w/2)*t.s + w/2 + t.dx - 0.5
			if ax < 0 || ax > w-1 {
				continue
			}
			x0 := int(ax)
			x1, fx := min(x0+1, w-1), ax-float64(x0)
			for c := 0; c < ch; c++ {
				v := (a[(y0*w+x0)*ch+c]*(1-fx)+a[(y0*w+x1)*ch+c]*fx)*(1-fy) +
					(a[(y1*w+x0)*ch+c]*(1-fx)+a[(y1*w+x1)*ch+c]*fx)*fy
				sum += math.Abs(b[(y*w+x)*ch+c] - v)
			}
			n++
		}
	}
	if n == 0 || float64(n) < minOverlap*w*h {
		return math.Inf(1)
	}
	return sum / float64(n*ch)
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

// meanSpread is how far frame i's 32x18 rgb values lie from the frame's
// mean in their channel, on average: 0 for a plain frame.
func (m *Measure) meanSpread(i int) float64 {
	px := m.rgb[m.clamp(i)*rgbBytes : (m.clamp(i)+1)*rgbBytes]
	var mean [3]float64
	for p, v := range px {
		mean[p%3] += float64(v)
	}
	for c := range mean {
		mean[c] /= rgbBytes / 3
	}
	d := 0.0
	for p, v := range px {
		d += math.Abs(float64(v) - mean[p%3])
	}
	return d / rgbBytes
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
		first, last, dip := min(k.first, b.first), max(k.last, b.last), k.dip || b.dip
		if b.hard != k.hard && b.hard || !b.hard && !k.hard {
			*k = b
		}
		k.first, k.last, k.dip = first, last, dip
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
	// How each change comes in. A cut found inside a move moves its
	// boundary to the cut, so classify in order before building scenes.
	chs := make([]change, len(bs))
	for i := range bs {
		prev := 0
		if i > 0 {
			prev = bs[i-1].frame
		}
		chs[i] = m.transition(&bs[i], prev, minLen)
	}
	var out []Scene
	start, opens := 0, OpensStart
	ch := change{at: -1}
	for i := 0; i <= len(bs); i++ {
		end := n
		if i < len(bs) {
			end = bs[i].frame
		}
		sc := Scene{Index: len(out) + 1, Start: float64(start) / fps, End: float64(end) / fps, OpensWith: opens,
			Kind: ch.kind, From: float64(ch.from) / fps, To: float64(start) / fps, Confidence: ch.confidence, Evidence: ch.evidence, first: ch.from, at: ch.at, cam: ch.cam}
		if ch.at >= 0 {
			sc.Still = m.FrameSeconds(m.SourceFrameOf(ch.at))
		}
		out = append(out, sc)
		if i < len(bs) {
			start, opens, ch = bs[i].frame, OpensTransition, chs[i]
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
