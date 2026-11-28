package cli

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("look", command{
		usage: "<film> <seconds> [--crop x,y,w,h] [--grid] [--ground #rrggbb]",
		help:  "write one exact frame at full size (or a crop, in % of the frame) and measure its content box and colours",
		run:   runLook,
	})
}

// box is a rectangle in % of the frame's width (x, w) and height (y, h).
type box struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// content is the box around what stands out, in % of the frame. Clipped
// names the edges of the crop it runs into (within clipPx) that lie inside
// the frame, where it may go on past the crop: clipped at the left or right,
// its width is unknown (w null); at the top or bottom, its height (h null).
// A box clipped only at the sides keeps its height: a crop through one
// capital of touching or glowing letters still gives the cap height. Note
// says which edges to widen the crop at. Ink is the main colour of what
// stands out.
type content struct {
	X       float64  `json:"x"`
	Y       float64  `json:"y"`
	W       *float64 `json:"w"`
	H       *float64 `json:"h"`
	Clipped []string `json:"clipped"`
	Note    string   `json:"note,omitempty"`
	Ink     string   `json:"ink"`
	// Lines are the rows of ink in the box, split at the gaps between them:
	// one per line of text (none when the box's height is unknown).
	Lines []textLine `json:"lines"`
}

// textLine is one line of text in a look box, in % of the frame: Y its
// top, H its height to the baseline (cap height, or ascender to baseline),
// and Descender how far its descenders (g, p, y) reach below the
// baseline, 0 for none.
type textLine struct {
	Y         float64 `json:"y"`
	H         float64 `json:"h"`
	Descender float64 `json:"descender"`
}

type lookResult struct {
	Seconds float64 `json:"seconds"` // the exact frame's time: cite it
	Path    string  `json:"path"`
	Width   int     `json:"width"` // px of the still
	Height  int     `json:"height"`
	Crop    *box    `json:"crop"`
	// Content is the box around what stands out (brighter or darker) from
	// the ground, in % of the frame: on one line of capitals, h is the cap
	// height.
	Content  *content `json:"content"`
	Mean     string   `json:"mean"`
	Dominant string   `json:"dominant"`
	// Ground is the colour the content is measured against: the one named
	// with --ground, else the dominant colour.
	Ground string `json:"ground"`
}

const (
	// A pixel stands out when its luma differs from the dominant colour's
	// by half the most any pixel of the crop does (its edge, half way up
	// the anti-aliasing), and by contentMin at least; a row or column
	// counts when contentPx pixels in it stand out.
	contentMin = 24.0
	contentPx  = 2
	// clipPx: content this close to an edge of the crop touches it.
	clipPx   = 1
	lookJPEG = 92 // JPEG quality of look stills
)

func runLook(c *Ctx, args []string) (any, error) {
	words, opts, err := parseFlags(args, []string{"crop", "ground"}, []string{"grid"})
	if err != nil {
		return nil, err
	}
	if len(words) != 2 {
		return nil, usagef("look takes a film and a time in seconds")
	}
	t, err := strconv.ParseFloat(words[1], 64)
	if err != nil || t < 0 {
		return nil, usagef("seconds must be a time in the film, got %q", words[1])
	}
	var crop *box
	if v, ok := opts["crop"]; ok {
		if crop, err = parseCrop(v); err != nil {
			return nil, err
		}
	}
	var ground *[3]float64
	if v, ok := opts["ground"]; ok {
		g, ok := parseHex(v)
		if !ok {
			return nil, usagef("--ground takes a colour as #rrggbb, got %q", v)
		}
		ground = &g
	}
	_, grid := opts["grid"]

	film, err := store.OpenFilm(words[0])
	if err != nil {
		return nil, err
	}
	m, cached, err := analyze.Load(film)
	if err != nil {
		return nil, err
	}
	if !cached {
		c.Note("measured %s into %s", film.Video, film.Dir)
	}
	if t > m.Duration()+0.0005 {
		return nil, fmt.Errorf("%.3f s is past the end of %s (%.3f s)", t, film.Title, m.Duration())
	}
	k := m.SourceFrame(t)
	sec := m.FrameSeconds(k)
	W, H := m.Info.Width, m.Info.Height
	px, err := ff.Frame(film.Video, m.SourceFPS(), k, W, H)
	if err != nil {
		return nil, err
	}

	r := cropRect(crop, W, H)
	img := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(img.Pix[(y-r.Min.Y)*img.Stride:], rgba(px[(y*W+r.Min.X)*3:(y*W+r.Max.X)*3]))
	}
	res := lookResult{Seconds: sec, Width: r.Dx(), Height: r.Dy(), Crop: crop}
	measureLook(img, r, W, H, ground, &res)
	if res.Content != nil && res.Content.Note != "" {
		c.Note("%s", res.Content.Note)
	}
	if grid {
		drawGrid(img, r, W, H)
	}

	name := fmt.Sprintf("%08.3f", sec)
	if crop != nil {
		name += fmt.Sprintf("_crop-%g-%g-%g-%g", crop.X, crop.Y, crop.W, crop.H)
	}
	if grid {
		name += "_grid"
	}
	rel := lookDir + "/" + name + ".jpg"
	res.Path = film.Path(filepath.FromSlash(rel))
	if err := os.MkdirAll(film.Path(lookDir), 0o755); err != nil {
		return nil, err
	}
	err = store.WriteVia(res.Path, func(tmp string) error {
		fh, err := os.Create(tmp)
		if err != nil {
			return err
		}
		if err := jpeg.Encode(fh, img, &jpeg.Options{Quality: lookJPEG}); err != nil {
			fh.Close()
			return err
		}
		return fh.Close()
	})
	if err != nil {
		return nil, err
	}
	if err := film.AddLook(store.LookImage{Seconds: sec, Path: rel, Clipped: lookClipped(res.Content)}); err != nil {
		return nil, err
	}
	// The frame is seen at its time, unless a sampled or fetched still of it
	// already makes it citable.
	if _, _, seen, err := seenStill(film, sec); err != nil {
		return nil, err
	} else if !seen {
		if err := film.AddRequestedFrames([]store.SeenFrame{{Seconds: sec, Path: rel}}); err != nil {
			return nil, err
		}
	}
	c.Note("frame at %.3f s (frame %d), %dx%d px; it counts as seen: cite it as %.3f", sec, k, r.Dx(), r.Dy(), sec)
	return res, nil
}

// cropRect is the crop's rectangle in px of a W×H frame (nil: the frame).
func cropRect(crop *box, W, H int) image.Rectangle {
	if crop == nil {
		return image.Rect(0, 0, W, H)
	}
	r := image.Rect(int(math.Round(crop.X/100*float64(W))), int(math.Round(crop.Y/100*float64(H))),
		int(math.Round((crop.X+crop.W)/100*float64(W))), int(math.Round((crop.Y+crop.H)/100*float64(H))))
	r.Max.X, r.Max.Y = max(r.Max.X, r.Min.X+1), max(r.Max.Y, r.Min.Y+1)
	return r
}

// parseCrop reads x,y,w,h in % of the frame.
func parseCrop(v string) (*box, error) {
	parts := strings.Split(v, ",")
	if len(parts) != 4 {
		return nil, usagef("--crop takes x,y,w,h in %% of the frame, got %q", v)
	}
	var n [4]float64
	for i, p := range parts {
		f, err := strconv.ParseFloat(strings.TrimSpace(p), 64)
		if err != nil || f < 0 {
			return nil, usagef("--crop takes x,y,w,h in %% of the frame, got %q", v)
		}
		n[i] = f
	}
	b := &box{X: n[0], Y: n[1], W: n[2], H: n[3]}
	if b.W <= 0 || b.H <= 0 || b.X+b.W > 100+1e-9 || b.Y+b.H > 100+1e-9 {
		return nil, usagef("--crop %s does not fit the frame: w and h must be above 0, x+w and y+h at most 100", v)
	}
	return b, nil
}

// rgba widens rgb24 pixels to RGBA.
func rgba(rgb []byte) []byte {
	out := make([]byte, len(rgb)/3*4)
	for i := 0; i < len(rgb)/3; i++ {
		out[4*i], out[4*i+1], out[4*i+2], out[4*i+3] = rgb[3*i], rgb[3*i+1], rgb[3*i+2], 255
	}
	return out
}

func hexOf(r, g, b float64) string {
	c := func(x float64) int { return max(0, min(255, int(math.Round(x)))) }
	return fmt.Sprintf("#%02x%02x%02x", c(r), c(g), c(b))
}

func luma(r, g, b float64) float64 { return 0.299*r + 0.587*g + 0.114*b }

// parseHex reads #rrggbb (or rrggbb).
func parseHex(s string) ([3]float64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	var out [3]float64
	if len(s) != 6 {
		return out, false
	}
	for c := range 3 {
		v, err := strconv.ParseUint(s[2*c:2*c+2], 16, 8)
		if err != nil {
			return out, false
		}
		out[c] = float64(v)
	}
	return out, true
}

// dominantOf is the dominant colour of the pixels of img that keep says to
// (all when keep is nil), and how many pixels there are. Colours are
// binned in 16 levels a channel; the dominant colour is the bin whose
// neighbourhood (one level either way) holds the most pixels, so a flat
// colour on a bin edge isn't split.
func dominantOf(img *image.RGBA, keep func(i int) bool) ([3]float64, int) {
	const q = 16
	var counts [q * q * q]int
	var sums [q * q * q][3]float64
	n := 0
	for i := 0; i < img.Rect.Dx()*img.Rect.Dy(); i++ {
		if keep != nil && !keep(i) {
			continue
		}
		n++
		p := img.Pix[4*i : 4*i+3]
		bin := int(p[0])/16*q*q + int(p[1])/16*q + int(p[2])/16
		counts[bin]++
		for c := range 3 {
			sums[bin][c] += float64(p[c])
		}
	}
	bestN := -1
	var dom [3]float64
	for bin, cnt := range counts {
		if cnt == 0 {
			continue
		}
		total, sum := 0, [3]float64{}
		r0, g0, b0 := bin/(q*q), bin/q%q, bin%q
		for dr := -1; dr <= 1; dr++ {
			for dg := -1; dg <= 1; dg++ {
				for db := -1; db <= 1; db++ {
					rr, gg, bb := r0+dr, g0+dg, b0+db
					if rr < 0 || gg < 0 || bb < 0 || rr >= q || gg >= q || bb >= q {
						continue
					}
					nb := rr*q*q + gg*q + bb
					total += counts[nb]
					for c := range 3 {
						sum[c] += sums[nb][c]
					}
				}
			}
		}
		if total > bestN {
			bestN = total
			for c := range 3 {
				dom[c] = sum[c] / float64(total)
			}
		}
	}
	return dom, n
}

// measureLook fills in the crop's mean and dominant colours and its content
// box, measured against ground (nil: the dominant colour). img is the crop
// r of a W×H frame.
func measureLook(img *image.RGBA, r image.Rectangle, W, H int, ground *[3]float64, res *lookResult) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	n := float64(w * h)
	var mean [3]float64
	for i := 0; i < w*h; i++ {
		for c := range 3 {
			mean[c] += float64(img.Pix[4*i+c])
		}
	}
	res.Mean = hexOf(mean[0]/n, mean[1]/n, mean[2]/n)
	dom, _ := dominantOf(img, nil)
	res.Dominant = hexOf(dom[0], dom[1], dom[2])
	g := dom
	if ground != nil {
		g = *ground
	}
	res.Ground = hexOf(g[0], g[1], g[2])

	gl := luma(g[0], g[1], g[2])
	diff := make([]float64, w*h)
	most := 0.0
	for i := range diff {
		p := img.Pix[4*i : 4*i+3]
		diff[i] = math.Abs(luma(float64(p[0]), float64(p[1]), float64(p[2])) - gl)
		most = max(most, diff[i])
	}
	if most < contentMin {
		return
	}
	thr := max(contentMin, most/2)
	rows, cols := make([]int, h), make([]int, w)
	for y := range h {
		for x := range w {
			if diff[y*w+x] >= thr {
				rows[y]++
				cols[x]++
			}
		}
	}
	span := func(v []int) (int, int, bool) {
		lo, hi := -1, -1
		for i, c := range v {
			if c >= min(contentPx, len(v)) {
				if lo < 0 {
					lo = i
				}
				hi = i
			}
		}
		return lo, hi, lo >= 0
	}
	y0, y1, okY := span(rows)
	x0, x1, okX := span(cols)
	if !okX || !okY {
		return
	}
	pc := func(px, size int) float64 { return round(100*float64(px)/float64(size), 2) }
	bw, bh := pc(x1-x0+1, W), pc(y1-y0+1, H)
	// The ink: the main colour of what stands out, inside the box.
	ink, _ := dominantOf(img, func(i int) bool {
		x, y := i%w, i/w
		return diff[i] >= thr && x >= x0 && x <= x1 && y >= y0 && y <= y1
	})
	res.Content = &content{X: pc(r.Min.X+x0, W), Y: pc(r.Min.Y+y0, H), W: &bw, H: &bh, Clipped: []string{}, Ink: hexOf(ink[0], ink[1], ink[2]), Lines: []textLine{}}
	for _, l := range splitLines(rows, y0, y1) {
		res.Content.Lines = append(res.Content.Lines, textLine{Y: pc(r.Min.Y+l.top, H), H: pc(l.base-l.top, H), Descender: pc(l.bottom+1-l.base, H)})
	}
	defer linesNote(res.Content)
	// An edge of the crop at the frame's own edge clips nothing.
	edges := []string{}
	for _, e := range []struct {
		name    string
		touches bool
	}{
		{"left", r.Min.X > 0 && x0 <= clipPx},
		{"top", r.Min.Y > 0 && y0 <= clipPx},
		{"right", r.Max.X < W && x1 >= w-1-clipPx},
		{"bottom", r.Max.Y < H && y1 >= h-1-clipPx},
	} {
		if e.touches {
			edges = append(edges, e.name)
		}
	}
	if len(edges) == 0 {
		return
	}
	c := res.Content
	c.Clipped = edges
	across := slices.Contains(edges, "left") || slices.Contains(edges, "right")
	down := slices.Contains(edges, "top") || slices.Contains(edges, "bottom")
	unknown := "size is"
	switch {
	case across && down:
		c.W, c.H = nil, nil
	case across:
		c.W, unknown = nil, "width is"
	default:
		c.H, unknown = nil, "height is"
	}
	c.Note = fmt.Sprintf("the content runs into the crop's %s edge%s and may go on past it, so its %s unknown: widen the crop there and look again",
		strings.Join(edges, ", "), map[bool]string{true: "s", false: ""}[len(edges) > 1], unknown)
	if !down {
		c.Note += "; its height stands"
	} else if !across {
		c.Note += "; its width stands"
	}
	if ground == nil {
		if g, flat := cornerGround(img, dom); !flat {
			c.Note += fmt.Sprintf("; the crop's ground isn't flat (a gradient, or its dominant colour %s is not its corners'), so the ground may be read as content: pass --ground %s (sampled from its corners) and look again", res.Dominant, hexOf(g[0], g[1], g[2]))
		}
	}
}

// The ground of a crop, from its corners: each corner's mean over a patch
// cornerPatch of the crop's shorter side (2 px at least). The ground is
// the per-channel median of the four; it is flat when the three corners
// nearest it lie within groundFlat of it on every channel (one corner may
// be the content's) and the dominant colour does too.
const (
	cornerPatch = 0.03
	groundFlat  = 24.0
)

// cornerGround is the crop's ground by its corners and whether it is flat
// with the dominant colour dom (see the comment above).
func cornerGround(img *image.RGBA, dom [3]float64) ([3]float64, bool) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	p := max(2, int(cornerPatch*float64(min(w, h))))
	p = min(p, w, h)
	var cs [4][3]float64
	for k, o := range [4][2]int{{0, 0}, {w - p, 0}, {0, h - p}, {w - p, h - p}} {
		for y := o[1]; y < o[1]+p; y++ {
			for x := o[0]; x < o[0]+p; x++ {
				for c := range 3 {
					cs[k][c] += float64(img.Pix[4*(y*w+x)+c])
				}
			}
		}
		for c := range 3 {
			cs[k][c] /= float64(p * p)
		}
	}
	var g [3]float64
	for c := range 3 {
		v := []float64{cs[0][c], cs[1][c], cs[2][c], cs[3][c]}
		slices.Sort(v)
		g[c] = (v[1] + v[2]) / 2
	}
	off := func(a [3]float64) float64 {
		d := 0.0
		for c := range 3 {
			d = max(d, math.Abs(a[c]-g[c]))
		}
		return d
	}
	ds := []float64{off(cs[0]), off(cs[1]), off(cs[2]), off(cs[3])}
	slices.Sort(ds)
	return g, ds[2] <= groundFlat && off(dom) <= groundFlat
}

// lookClipped is the clipped edges of a look's content box, for the look
// record: none when there is no box.
func lookClipped(c *content) []string {
	if c == nil {
		return []string{}
	}
	return c.Clipped
}

// gridColour is the grid's lines and labels: magenta, rare in films.
var gridColour = color.RGBA{255, 0, 255, 255}

// drawGrid draws a line at every 10 % of the frame that falls inside the
// crop r (img holds the crop), each labelled with its %: across the top for
// the upright lines, down the left for the level ones.
func drawGrid(img *image.RGBA, r image.Rectangle, W, H int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	thick := max(1, int(math.Round(float64(min(W, H))/1000)))
	// Digits 3x5 cells, at least 2 px a cell so they read on a small crop.
	scale := max(2, int(math.Round(float64(min(w, h))/150)))
	for p := 1; p < 10; p++ {
		x := int(math.Round(float64(p)*float64(W)/10)) - r.Min.X
		if x >= 0 && x < w {
			for y := range h {
				for d := range thick {
					if x+d < w {
						img.SetRGBA(x+d, y, gridColour)
					}
				}
			}
			label(img, x+thick+scale, scale, p*10, scale)
		}
		y := int(math.Round(float64(p)*float64(H)/10)) - r.Min.Y
		if y >= 0 && y < h {
			for x := range w {
				for d := range thick {
					if y+d < h {
						img.SetRGBA(x, y+d, gridColour)
					}
				}
			}
			label(img, scale, y+thick+scale, p*10, scale)
		}
	}
}

// digits is a 3x5 bitmap font, one row a string.
var digits = [10][5]string{
	{"###", "#.#", "#.#", "#.#", "###"}, {".#.", "##.", ".#.", ".#.", "###"},
	{"###", "..#", "###", "#..", "###"}, {"###", "..#", "###", "..#", "###"},
	{"#.#", "#.#", "###", "..#", "..#"}, {"###", "#..", "###", "..#", "###"},
	{"###", "#..", "###", "#.#", "###"}, {"###", "..#", "..#", "..#", "..#"},
	{"###", "#.#", "###", "#.#", "###"}, {"###", "#.#", "###", "..#", "###"},
}

// label writes n at (x, y) in the grid colour on a black backing, each font
// pixel s px.
func label(img *image.RGBA, x, y, n, s int) {
	text := strconv.Itoa(n)
	bw, bh := (len(text)*4+1)*s, 7*s
	b := img.Rect
	for yy := y; yy < y+bh && yy < b.Max.Y; yy++ {
		for xx := x; xx < x+bw && xx < b.Max.X; xx++ {
			img.SetRGBA(xx, yy, color.RGBA{0, 0, 0, 255})
		}
	}
	for i, ch := range text {
		for row, bits := range digits[ch-'0'] {
			for col, bit := range bits {
				if bit != '#' {
					continue
				}
				for dy := range s {
					for dx := range s {
						px, py := x+s+(i*4+col)*s+dx, y+s+row*s+dy
						if px < b.Max.X && py < b.Max.Y {
							img.SetRGBA(px, py, gridColour)
						}
					}
				}
			}
		}
	}
}
