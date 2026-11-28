package cli

import (
	"math"
	"os"
	"slices"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

// Arrivals: the moments text or a mark arrives on screen, as the sampling
// pass measured them (arrivals.json: analysis frames, see analyze/edges.go),
// joined into arrivals and placed in the frame, for the task file and
// validate.

const (
	// arrivalGap joins arrival frames this close (seconds) into one arrival:
	// letters typing on, squares landing one after another.
	arrivalGap = 0.25
	// arrivalBefore is how many analysis frames before an arrival's first
	// frame the picture is taken as it was before: what arrives comes
	// sharply (within two frames), and a drifting camera shifts the picture
	// little in so few.
	arrivalBefore = 3
	// arrivalLevel is how much a pixel of the 80x45 luma frame must change
	// (of 255) to count as part of what arrived.
	arrivalLevel = 24
	lumaW, lumaH = 80, 45
	lumaFile     = "luma80x45.bin"
	arrivalsFile = "arrivals.json"
)

type arrivalsRec struct {
	store.Stamp
	Frames []int `json:"frames"`
	// Shows is, for each frame, the first frame its ink shows in (none in a
	// file from before it was kept: the frames themselves).
	Shows []int `json:"shows,omitempty"`
	// Leaving are those of the frames where more ink went than came.
	Leaving []int `json:"leaving,omitempty"`
}

// filmArrivals reads the film's measured arrivals, joined (see arrivalGap)
// within each scene and placed by the box of what changed from before the
// first frame to the last, in % of the frame. None when the record is
// missing or stale.
func filmArrivals(film store.Film, m *analyze.Measure, scenes []analyze.Scene) []bd.Arrival {
	out := []bd.Arrival{}
	var rec arrivalsRec
	if ok, _ := store.ReadStamped(film.Path(arrivalsFile), m.Stamp, &rec); !ok || len(rec.Frames) == 0 {
		return out
	}
	luma, err := os.ReadFile(film.Path(lumaFile))
	if err != nil || len(luma) != m.Frames*lumaW*lumaH {
		luma = nil
	}
	sceneOf := func(k int) analyze.Scene {
		t := float64(k) / m.FPS
		s := scenes[0]
		for _, x := range scenes {
			if x.Start <= t+1e-6 {
				s = x
			}
		}
		return s
	}
	gap := max(1, int(math.Round(arrivalGap*m.FPS)))
	for i := 0; i < len(rec.Frames); {
		first, sc := rec.Frames[i], sceneOf(rec.Frames[i])
		j := i
		for j+1 < len(rec.Frames) && rec.Frames[j+1]-rec.Frames[j] <= gap && sceneOf(rec.Frames[j+1]).Index == sc.Index {
			j++
		}
		last := rec.Frames[j]
		// Leaving when more ink went than came over most of its frames.
		goes := 0
		for _, k := range rec.Frames[i : j+1] {
			if slices.Contains(rec.Leaving, k) {
				goes++
			}
		}
		leaving := 2*goes > j+1-i
		// From the first frame its ink shows in, which may come before it
		// settles (a caption fading in, a first letter typed), or, leaving,
		// starts to go; a frame of the other kind dates nothing.
		shows := first
		if len(rec.Shows) == len(rec.Frames) {
			for x, s := range rec.Shows[i : j+1] {
				if s >= int(math.Ceil(sc.Start*m.FPS-1e-6)) && slices.Contains(rec.Leaving, rec.Frames[i+x]) == leaving {
					shows = min(shows, s)
				}
			}
		}
		a := bd.Arrival{Scene: sc.Index, From: m.FrameSeconds(m.SourceFrameOf(shows)), To: m.FrameSeconds(m.SourceFrameOf(last)), Leaving: leaving}
		if luma != nil {
			lo := int(math.Ceil(sc.Start * m.FPS))
			hi := min(m.Frames-1, int(math.Floor(sc.End*m.FPS))-1)
			before := max(lo, min(first-arrivalBefore, shows-1))
			after := min(hi, last+1)
			if before < first && after >= last {
				a.Box = changedBox(luma[before*lumaW*lumaH:(before+1)*lumaW*lumaH], luma[after*lumaW*lumaH:(after+1)*lumaW*lumaH])
			}
		}
		out = append(out, a)
		i = j + 1
	}
	return out
}

// arrivalShift is the most (pixels of the 80x45 frame, each way) b is
// shifted to line up with a before they are compared: a drifting camera
// moves the whole picture a little between the two.
const arrivalShift = 3

// changedBox is the box (x, y, w, h in % of the frame) around the pixels
// that changed from a to b, once b is shifted (up to arrivalShift) to line
// up with a best: those changed by arrivalLevel or more, else by half that
// (a typed letter is faint at this size), each with a changed neighbour (a
// lone pixel is noise). Nil when none did, or when the change covers over
// half the frame (the picture changed as a whole: no place to give).
func changedBox(a, b []byte) *[4]float64 {
	// The shift with the least mean difference over the pixels both cover.
	diff := func(dx, dy int) []float64 {
		d := make([]float64, lumaW*lumaH)
		for y := range lumaH {
			for x := range lumaW {
				sx, sy := x+dx, y+dy
				if sx < 0 || sy < 0 || sx >= lumaW || sy >= lumaH {
					d[y*lumaW+x] = -1
					continue
				}
				d[y*lumaW+x] = math.Abs(float64(a[y*lumaW+x]) - float64(b[sy*lumaW+sx]))
			}
		}
		return d
	}
	var best []float64
	bestMean := math.Inf(1)
	for dy := -arrivalShift; dy <= arrivalShift; dy++ {
		for dx := -arrivalShift; dx <= arrivalShift; dx++ {
			d := diff(dx, dy)
			sum, n := 0.0, 0
			for _, v := range d {
				if v >= 0 {
					sum, n = sum+v, n+1
				}
			}
			// The unshifted picture wins a tie.
			if mean := sum / float64(max(1, n)); mean < bestMean-1e-9 || mean <= bestMean+1e-9 && dx == 0 && dy == 0 {
				best, bestMean = d, mean
			}
		}
	}
	for _, level := range []float64{arrivalLevel, arrivalLevel / 2} {
		changed := func(x, y int) bool {
			return x >= 0 && y >= 0 && x < lumaW && y < lumaH && best[y*lumaW+x] >= level
		}
		x0, y0, x1, y1 := lumaW, lumaH, -1, -1
		for y := range lumaH {
			for x := range lumaW {
				if !changed(x, y) || !(changed(x-1, y) || changed(x+1, y) || changed(x, y-1) || changed(x, y+1)) {
					continue
				}
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
		if x1 < 0 {
			continue
		}
		if (x1+1-x0)*(y1+1-y0)*2 > lumaW*lumaH {
			return nil
		}
		pct := func(v, n int) float64 { return math.Round(float64(v)/float64(n)*1000) / 10 }
		return &[4]float64{pct(x0, lumaW), pct(y0, lumaH), pct(x1+1-x0, lumaW), pct(y1+1-y0, lumaH)}
	}
	return nil
}
