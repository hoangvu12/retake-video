// Package analyze measures films and finds their scenes.
package analyze

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"

	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

// measureVersion changes whenever the cached measurements change meaning, so
// old caches are re-measured.
const measureVersion = 7

// Decode sizes. ffmpeg's scale squashes every aspect to 16:9; the thresholds
// in scenes.go were tuned on these sizes.
const (
	grayW, grayH = 160, 90 // luma, for frame-to-frame change
	cellPx       = 5       // block side: 160x90 -> 32x18 cells
	cellsW       = grayW / cellPx
	cellsH       = grayH / cellPx
	rgbW, rgbH   = 32, 18 // colour, for before/after picture distance
	rgbBytes     = rgbW * rgbH * 3
	fineBytes    = fineW * fineH // luma, for fitting part of the frame (see layers.go)

	// maxFPS caps the analysis rate. The thresholds are per frame and were
	// tuned at 24-30 fps; at 60 fps a change spreads over twice the frames
	// at half the size and slips under them. Faster films are analysed at
	// fps/d for the smallest whole d that gets to maxFPS or below.
	maxFPS = 30.0
)

// analysisFPS is the rate a film with this frame rate is measured at.
func analysisFPS(fps float64) float64 {
	d := math.Ceil(fps/maxFPS - 1e-9)
	return fps / max(1, d)
}

// Measure is everything scene detection (and later frame sampling) needs
// from a film, cached in the film folder.
type Measure struct {
	store.Stamp         // the video measured, and measureVersion
	Info        ff.Info `json:"info"`
	FPS         float64 `json:"fps"`    // analysis rate: frame i shows the film at i/FPS
	Frames      int     `json:"frames"` // decoded frames, n
	// Diff signals, index i = change from frame i to frame i+1 (n-1 values).
	Whole  []float64 `json:"whole"`  // mean |Δ| over 160x90 luma pixels
	Blocks []float64 `json:"blocks"` // mean |Δ| over 18x32 5x5-block means
	Cover  []float64 `json:"cover"`  // share of 5x5 blocks whose mean moved > coverLevel
	// Motion is the camera's step from frame i to frame i+1 (n-1 values; see
	// Step).
	Motion []Step `json:"motion"`
	// Spans is the camera's move from frame i to frame i+spanFrames, found
	// finely (n-spanFrames values, or none).
	Spans []Step `json:"spans"`
	// SharpX and SharpY are per frame how sharp the 160x90 luma picture is
	// along x and along y (see sharpness), n values.
	SharpX []float64 `json:"sharpX"`
	SharpY []float64 `json:"sharpY"`

	rgb     []byte                     // n frames of 32x18 rgb24, in rgb32x18.bin
	fine    []byte                     // n frames of fineW x fineH luma, in luma80x45.bin
	src     string                     // the video measured, for sharp stills (see sharpLuma)
	film    store.Film                 // the film folder it was loaded from (none: not kept)
	scenes  []Scene                    // the scenes found, on first use (see Scenes)
	derived map[string]json.RawMessage // derived.json's entries, on first use (see memo)
	sharp   map[int][]float64
	// arrived are the frames things arrive at (see arrivals), from
	// arrivals.json, kept by Detail; nil when it never ran.
	arrived []int
	levels  []float64 // burst levels per diff, computed on first use
	edges   []float32 // per frame, edgeCells edge shares, from Detail (not cached)
	faint   []float32 // the same at faintLevel (see edgeMap), from Detail (not cached)
}

const (
	measureFile  = "measure.json"
	rgbFile      = "rgb32x18.bin"
	fineFile     = "luma80x45.bin"
	arrivalsFile = "arrivals.json"
)

// Load returns the film's measurements, from the cache while the source is
// unchanged, else by decoding the film (and caching the result). cached says
// which.
func Load(f store.Film) (m *Measure, cached bool, err error) {
	stamp, err := f.StampFor(measureVersion)
	if err != nil {
		return nil, false, err
	}
	if m, ok := loadCache(f, stamp); ok {
		m.src = f.Video
		m.readArrivals(f, stamp)
		m.film = f
		return m, true, nil
	}
	m, err = measure(f.Video)
	if err != nil {
		return nil, false, err
	}
	m.Stamp = stamp
	m.src = f.Video
	m.film = f
	// rgb first: measure.json is what makes the pair valid.
	if err := store.WriteFile(f.Path(rgbFile), m.rgb); err != nil {
		return nil, false, err
	}
	if err := store.WriteFile(f.Path(fineFile), m.fine); err != nil {
		return nil, false, err
	}
	if err := store.WriteJSON(f.Path(measureFile), m); err != nil {
		return nil, false, err
	}
	return m, false, nil
}

// arrivalsRec is arrivals.json: the frames things arrive at (see
// arrivals), stamped like measure.json, and for each the first frame its
// ink shows in (Shows, as long as Frames; none in a file from before).
type arrivalsRec struct {
	store.Stamp
	Frames []int `json:"frames"`
	Shows  []int `json:"shows,omitempty"`
	// Leaving are the frames of those where more ink goes than comes (see
	// leavingShare).
	Leaving []int `json:"leaving,omitempty"`
}

// readArrivals reads arrivals.json into m.arrived while it stands.
func (m *Measure) readArrivals(f store.Film, want store.Stamp) {
	var rec arrivalsRec
	if ok, _ := store.ReadStamped(f.Path(arrivalsFile), want, &rec); ok && rec.Frames != nil {
		m.arrived = rec.Frames
	}
}

func loadCache(f store.Film, want store.Stamp) (*Measure, bool) {
	var m Measure
	if ok, _ := store.ReadStamped(f.Path(measureFile), want, &m); !ok || m.Frames < 2 || len(m.Whole) != m.Frames-1 ||
		len(m.Motion) != m.Frames-1 || len(m.Spans) != max(0, m.Frames-m.spanFrames()) || len(m.SharpX) != m.Frames || len(m.SharpY) != m.Frames {
		return nil, false
	}
	rgb, err := os.ReadFile(f.Path(rgbFile))
	if err != nil || len(rgb) != m.Frames*rgbBytes {
		return nil, false
	}
	fine, err := os.ReadFile(f.Path(fineFile))
	if err != nil || len(fine) != m.Frames*fineBytes {
		return nil, false
	}
	m.fine = fine
	m.rgb = rgb
	return &m, true
}

func measure(src string) (*Measure, error) {
	info, err := ff.Probe(src)
	if err != nil {
		return nil, err
	}
	if info.FPS <= 0 {
		return nil, fmt.Errorf("cannot read the frame rate of %s", src)
	}
	fps := analysisFPS(info.FPS)
	gray, err := ff.FramesAt(src, fps, grayW, grayH, 1)
	if err != nil {
		return nil, err
	}
	rgb, err := ff.FramesAt(src, fps, rgbW, rgbH, 3)
	if err != nil {
		return nil, err
	}
	n := min(len(gray), len(rgb))
	if n < 2 {
		return nil, errors.New("the film has fewer than two frames")
	}
	m := &Measure{Info: info, FPS: fps, Frames: n,
		Whole: make([]float64, n-1), Blocks: make([]float64, n-1), Cover: make([]float64, n-1),
		SharpX: make([]float64, n), SharpY: make([]float64, n)}
	for i := range n {
		m.SharpX[i], m.SharpY[i] = sharpness(gray[i], grayW, grayH)
	}
	prev := cellMeans(gray[0])
	for i := 0; i < n-1; i++ {
		a, b := gray[i], gray[i+1]
		s := 0
		for p := range a {
			d := int(a[p]) - int(b[p])
			if d < 0 {
				d = -d
			}
			s += d
		}
		m.Whole[i] = float64(s) / float64(len(a))
		next := cellMeans(b)
		var bs float64
		moved := 0
		for c := range next {
			d := math.Abs(next[c] - prev[c])
			bs += d
			if d > coverLevel {
				moved++
			}
		}
		m.Blocks[i] = bs / float64(len(next))
		m.Cover[i] = float64(moved) / float64(len(next))
		prev = next
	}
	m.rgb = make([]byte, 0, n*rgbBytes)
	for _, fr := range rgb[:n] {
		m.rgb = append(m.rgb, fr...)
	}
	m.fine = make([]byte, 0, n*fineBytes)
	for _, g := range gray[:n] {
		m.fine = append(m.fine, halve(g)...)
	}
	m.Motion, m.Spans = m.measureSteps()
	return m, nil
}

// cellMeans is the 18x32 grid of 5x5 block means of one 160x90 gray frame.
func cellMeans(g []byte) []float64 {
	out := make([]float64, cellsW*cellsH)
	for y := 0; y < grayH; y++ {
		row := g[y*grayW : (y+1)*grayW]
		for x, v := range row {
			out[(y/cellPx)*cellsW+x/cellPx] += float64(v)
		}
	}
	for i := range out {
		out[i] /= cellPx * cellPx
	}
	return out
}

// Dist is the mean absolute difference of frames i and j at 32x18 rgb,
// 0..255. Indexes are clamped to the film.
func (m *Measure) Dist(i, j int) float64 {
	i, j = m.clamp(i), m.clamp(j)
	a, b := m.rgb[i*rgbBytes:(i+1)*rgbBytes], m.rgb[j*rgbBytes:(j+1)*rgbBytes]
	s := 0
	for p := range a {
		d := int(a[p]) - int(b[p])
		if d < 0 {
			d = -d
		}
		s += d
	}
	return float64(s) / rgbBytes
}

func (m *Measure) clamp(i int) int { return max(0, min(m.Frames-1, i)) }

// The film's own frame grid. Analysis frames sit on it (the analysis rate
// is the film's rate divided by a whole number), and every still the CLI
// writes is one frame of it, labelled with that frame's time.

// SourceFPS is the film's own frame rate.
func (m *Measure) SourceFPS() float64 {
	if m.Info.FPS > 0 {
		return m.Info.FPS
	}
	return m.FPS
}

// SourceFrame is the film's frame nearest t seconds, within the analysed
// film.
func (m *Measure) SourceFrame(t float64) int {
	fps := m.SourceFPS()
	last := int(math.Floor(float64(m.Frames-1)/m.FPS*fps + 1e-6))
	return max(0, min(last, int(math.Round(t*fps))))
}

// FrameSeconds is the time of the film's frame k, to the millisecond: the
// label of its still.
func (m *Measure) FrameSeconds(k int) float64 {
	return math.Round(float64(k)/m.SourceFPS()*1000) / 1000
}

// SourceFrameOf is the film's frame that analysis frame i shows.
func (m *Measure) SourceFrameOf(i int) int { return m.SourceFrame(float64(i) / m.FPS) }

// Duration is the length of the decoded film, n/fps.
func (m *Measure) Duration() float64 { return float64(m.Frames) / m.FPS }
