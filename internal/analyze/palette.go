package analyze

import (
	"fmt"
	"math"
	"sort"
)

// Palette is the film's measured colours: the dominant colours of the whole
// film and of each scene, largest share first. It is measured from every
// analysed frame (32x18 rgb, at the analysis rate), so a colour's share is
// the part of the picture it covers over the running time.
type Palette struct {
	Colours []Colour       `json:"colours"`
	Scenes  []ScenePalette `json:"scenes"`
	Method  string         `json:"method"`
}

// Colour is one dominant colour and the share (0 to 1) of the picture it
// covers.
type Colour struct {
	Hex   string  `json:"hex"` // #rrggbb
	Share float64 `json:"share"`
}

// ScenePalette is one scene's dominant colours.
type ScenePalette struct {
	Index   int      `json:"index"`
	Colours []Colour `json:"colours"`
}

const paletteMethod = "Dominant colours of every analysed frame (32x18 px, at the analysis frame rate): a median cut into " +
	"16 boxes, colours closer than 40 (RGB distance) merged; share is the part of the picture a colour covers over the " +
	"film's (or scene's) running time. Up to 8 colours of 1 % or more for the film, up to 4 of 5 % or more per scene."

const (
	paletteBoxes      = 16
	paletteMerge      = 40.0 // RGB distance under which two colours are one
	filmColours       = 8
	filmMinShare      = 0.01
	sceneColours      = 4
	sceneMinShare     = 0.05
	paletteQuantShift = 3 // 5 bits a channel
)

// Palette measures the film's dominant colours, and each scene's.
func (m *Measure) Palette(scenes []Scene) Palette {
	p := Palette{Colours: m.dominant(0, m.Frames, filmColours, filmMinShare), Scenes: []ScenePalette{}, Method: paletteMethod}
	for _, s := range scenes {
		from := m.clamp(int(math.Ceil(s.Start*m.FPS - 1e-6)))
		to := max(from+1, min(m.Frames, int(math.Ceil(s.End*m.FPS-1e-6))))
		p.Scenes = append(p.Scenes, ScenePalette{Index: s.Index, Colours: m.dominant(from, to, sceneColours, sceneMinShare)})
	}
	return p
}

// bin is one cell of the colour histogram: how many pixels fell in it and
// the sum of their colours.
type bin struct {
	q   [3]int // quantized colour
	n   float64
	sum [3]float64
}

// dominant is the median cut of frames [from, to): up to keep colours of at
// least minShare, largest first.
func (m *Measure) dominant(from, to, keep int, minShare float64) []Colour {
	hist := map[int]*bin{}
	total := 0.0
	for i := from; i < to; i++ {
		px := m.rgb[i*rgbBytes : (i+1)*rgbBytes]
		for p := 0; p < len(px); p += 3 {
			r, g, b := int(px[p]), int(px[p+1]), int(px[p+2])
			q := [3]int{r >> paletteQuantShift, g >> paletteQuantShift, b >> paletteQuantShift}
			k := q[0]<<10 | q[1]<<5 | q[2]
			h := hist[k]
			if h == nil {
				h = &bin{q: q}
				hist[k] = h
			}
			h.n++
			h.sum[0] += float64(r)
			h.sum[1] += float64(g)
			h.sum[2] += float64(b)
			total++
		}
	}
	if total == 0 {
		return []Colour{}
	}
	all := make([]*bin, 0, len(hist))
	for _, h := range hist {
		all = append(all, h)
	}
	// Map order is random: sort so the cut is the same every time.
	sort.Slice(all, func(i, j int) bool {
		return all[i].q[0]<<10|all[i].q[1]<<5|all[i].q[2] < all[j].q[0]<<10|all[j].q[1]<<5|all[j].q[2]
	})

	boxes := [][]*bin{all}
	for len(boxes) < paletteBoxes {
		best, bestScore, axis := -1, 0.0, 0
		for i, bx := range boxes {
			a, span := widest(bx)
			if score := weight(bx) * float64(span); span > 0 && score > bestScore {
				best, bestScore, axis = i, score, a
			}
		}
		if best < 0 {
			break
		}
		lo, hi := split(boxes[best], axis)
		boxes[best] = lo
		boxes = append(boxes, hi)
	}

	type group struct {
		n   float64
		sum [3]float64
	}
	groups := make([]group, len(boxes))
	for i, bx := range boxes {
		for _, h := range bx {
			groups[i].n += h.n
			for c := range 3 {
				groups[i].sum[c] += h.sum[c]
			}
		}
	}
	mean := func(g group) [3]float64 { return [3]float64{g.sum[0] / g.n, g.sum[1] / g.n, g.sum[2] / g.n} }
	// Merge the closest pair while any two are near the same colour.
	for {
		bi, bj, bd := -1, -1, paletteMerge
		for i := range groups {
			for j := i + 1; j < len(groups); j++ {
				a, b := mean(groups[i]), mean(groups[j])
				if d := math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2])); d < bd {
					bi, bj, bd = i, j, d
				}
			}
		}
		if bi < 0 {
			break
		}
		groups[bi].n += groups[bj].n
		for c := range 3 {
			groups[bi].sum[c] += groups[bj].sum[c]
		}
		groups = append(groups[:bj], groups[bj+1:]...)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].n > groups[j].n })

	out := []Colour{}
	for _, g := range groups {
		share := g.n / total
		if share < minShare || len(out) == keep {
			break
		}
		c := mean(g)
		out = append(out, Colour{
			Hex:   fmt.Sprintf("#%02x%02x%02x", int(math.Round(c[0])), int(math.Round(c[1])), int(math.Round(c[2]))),
			Share: math.Round(share*1000) / 1000,
		})
	}
	return out
}

func weight(bx []*bin) float64 {
	w := 0.0
	for _, h := range bx {
		w += h.n
	}
	return w
}

// widest is the channel along which the box's colours spread most, and how
// far.
func widest(bx []*bin) (axis, span int) {
	for c := range 3 {
		lo, hi := math.MaxInt, math.MinInt
		for _, h := range bx {
			lo, hi = min(lo, h.q[c]), max(hi, h.q[c])
		}
		if hi-lo > span {
			axis, span = c, hi-lo
		}
	}
	return axis, span
}

// split cuts a box along axis at its weighted median, leaving both halves
// non-empty.
func split(bx []*bin, axis int) (lo, hi []*bin) {
	s := append([]*bin{}, bx...)
	sort.SliceStable(s, func(i, j int) bool { return s[i].q[axis] < s[j].q[axis] })
	half, acc := weight(s)/2, 0.0
	cut := 1
	for i, h := range s {
		acc += h.n
		if acc >= half {
			cut = i + 1
			break
		}
	}
	// Never cut between bins of the same value, and keep both halves.
	for cut < len(s) && s[cut].q[axis] == s[cut-1].q[axis] {
		cut++
	}
	if cut == len(s) {
		cut = len(s) - 1
		for cut > 1 && s[cut].q[axis] == s[cut-1].q[axis] {
			cut--
		}
	}
	return s[:cut], s[cut:]
}
