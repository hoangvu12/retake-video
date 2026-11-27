package analyze

import "math"

// Title cards (ours): text on a plain ground, held, as a launch film's
// chapter cards ("Use Codex in the ChatGPT mobile app" typing on, dark on
// off-white).
//
// A frame (32x18 rgb) is on a card when its ground, each channel's median
// cell, covers cardGround of its cells (cells within cardDev of it, mean
// over the channels), and what stands off it (cells over cardInk from it)
// fits in a band at most cardBand of the frame's height: lines of type, not
// a picture. A run of such frames on one ground (within cardDev), with the
// plain ground before its first line counted in, is a card when it holds
// cardHold seconds or more and its fullest frame's ink is a line: at least
// cardLine times as wide as it is tall, in the source's pixels. The card
// types on when its first frame with ink has under typedShare of the ink its
// fullest frame has. A card's start and end snap to a scene change within
// cardSnap seconds.
//
// Measured on Codex: its four cards cover 97-99% of the frame with the
// ground; its lines run 1 to 3 cells tall and 8 to 18 wide. Its screen
// demos on a purple gradient leave under 60% within cardDev of the median.
const (
	cardDev    = 10.0
	cardInk    = 24.0
	cardGround = 0.8
	cardBand   = 0.45
	cardHold   = 1.0 // seconds
	cardLine   = 2.0
	typedShare = 0.6
	cardSnap   = 0.5 // seconds
)

// TitleCard is a title card on screen from Start to End seconds; TypesOn
// says its text arrives a little at a time.
type TitleCard struct {
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	TypesOn bool    `json:"typesOn"`
}

// cardFrame is how frame i reads as a card: on one is false when it is
// none; ink the cells standing off the ground and w, h the box around them,
// in cells.
type cardFrame struct {
	on     bool
	ground [3]float64
	ink    int
	w, h   int
}

func (m *Measure) cardFrame(i int) cardFrame {
	px := m.rgb[i*rgbBytes : (i+1)*rgbBytes]
	var g [3]float64
	for c := range 3 {
		v := make([]float64, 0, rgbW*rgbH)
		for p := c; p < rgbBytes; p += 3 {
			v = append(v, float64(px[p]))
		}
		g[c] = median(v)
	}
	ground, ink := 0, 0
	x0, y0, x1, y1 := rgbW, rgbH, -1, -1
	for p := 0; p < rgbBytes; p += 3 {
		d := (math.Abs(float64(px[p])-g[0]) + math.Abs(float64(px[p+1])-g[1]) + math.Abs(float64(px[p+2])-g[2])) / 3
		if d <= cardDev {
			ground++
		}
		if d > cardInk {
			ink++
			x, y := (p/3)%rgbW, (p/3)/rgbW
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
		}
	}
	f := cardFrame{ground: g, ink: ink}
	if ink > 0 {
		f.w, f.h = x1-x0+1, y1-y0+1
	}
	f.on = float64(ground) >= cardGround*rgbW*rgbH && float64(f.h) <= cardBand*rgbH
	return f
}

// TitleCards finds the film's title cards (see the comment at the top).
func (m *Measure) TitleCards(scenes []Scene) []TitleCard {
	out := []TitleCard{}
	n := m.Frames
	frames := make([]cardFrame, n)
	for i := range frames {
		frames[i] = m.cardFrame(i)
	}
	same := func(a, b [3]float64) bool {
		return (math.Abs(a[0]-b[0])+math.Abs(a[1]-b[1])+math.Abs(a[2]-b[2]))/3 <= cardDev
	}
	// The source's cell is this many times as wide as it is tall.
	cell := 1.0
	if m.Info.Width > 0 && m.Info.Height > 0 {
		cell = float64(m.Info.Width) / rgbW / (float64(m.Info.Height) / rgbH)
	}
	hold := int(math.Round(cardHold * m.FPS))
	for i := 0; i < n; i++ {
		if !frames[i].on {
			continue
		}
		j := i
		for j+1 < n && frames[j+1].on && same(frames[j+1].ground, frames[i].ground) {
			j++
		}
		// The fullest frame, and the first with ink.
		full, first, inked := -1, -1, 0
		for k := i; k <= j; k++ {
			f := frames[k]
			if f.ink == 0 {
				continue
			}
			inked++
			if first < 0 {
				first = k
			}
			if full < 0 || f.ink > frames[full].ink {
				full = k
			}
		}
		if full >= 0 && inked >= hold && float64(frames[full].w)*cell >= cardLine*float64(frames[full].h) {
			c := TitleCard{Start: m.snap(float64(i)/m.FPS, scenes), End: m.snap(float64(j+1)/m.FPS, scenes),
				TypesOn: float64(frames[first].ink) < typedShare*float64(frames[full].ink)}
			out = append(out, c)
		}
		i = j
	}
	return out
}

// snap moves t to the nearest scene change (or the film's start or end)
// within cardSnap seconds, to the millisecond.
func (m *Measure) snap(t float64, scenes []Scene) float64 {
	edges := []float64{0, m.Duration()}
	for _, s := range scenes[min(1, len(scenes)):] {
		edges = append(edges, s.Start)
	}
	best, by := t, cardSnap
	for _, e := range edges {
		if d := math.Abs(e - t); d <= by {
			best, by = e, d
		}
	}
	return sec3(best)
}
