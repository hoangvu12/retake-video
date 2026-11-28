package analyze

import (
	"fmt"
	"math"
	"strings"
)

// Motion by region (ours): the 32x18 luma frame cut into tilesX x tilesY
// tiles, each judged on its own, so a move of part of the frame is not read
// as the camera's.
//
// Between two frames a tile is
//   - flat: under tileTexture of detail in both (a plain ground, which fits
//     any move and tells nothing);
//   - still: it changes by under tileStill with no move;
//   - carried: the whole frame's move (when there is one) leaves under
//     tileExplain of its change with no move;
//   - moving: a shift of its own (searched within tileReach px) leaves under
//     tileExplain of its change with no move, and the whole frame's move
//     does not;
//   - changed: nothing explains it (a fade, graphics appearing, a picture
//     changing shape).
//
// Measured on the fixtures (a still card over a sliding pattern, a panel
// scaling on a held ground, graphics fading in) and three launch films:
// Timeless's headline and dial hold under 0.6 while the cards under them
// move 3-12 a step; Codex's still phone holds under 0.5 while the thread
// inside it scrolls.
const (
	tilesX, tilesY = 4, 3
	tileW, tileH   = rgbW / tilesX, rgbH / tilesY
	tileTexture    = 1.5 // mean |luma gradient| at 32x18, 0..255
	tileStill      = 1.0 // mean |Δ| with no move, as Step's D
	tileExplain    = 0.5
	tileCloser     = 0.8
	tileBarely     = 0.5 // px: a move shifting a tile less tells nothing about it
	tileReach      = 3.0 // px either way, around no move and the frame's move
)

// Tile kinds.
const (
	tileFlat = iota
	tileStillK
	tileCarried
	tileMoving
	tileChanged
)

// tileFit is one tile's judgement between two frames: its kind and, when it
// moves, its own shift (as Step's: > 0 the picture moves left, up).
type tileFit struct {
	kind   int
	sx, sy float64
}

// regionFits judges every tile between luma frames a and b, given the whole
// frame's move t (identity for none).
func regionFits(a, b []float64, t xform) [tilesX * tilesY]tileFit {
	var out [tilesX * tilesY]tileFit
	moved := t.s != 1 || t.dx != 0 || t.dy != 0
	for ty := range tilesY {
		for tx := range tilesX {
			x0, y0 := tx*tileW, ty*tileH
			k := &out[ty*tilesX+tx]
			if texture(a, x0, y0) < tileTexture && texture(b, x0, y0) < tileTexture {
				k.kind = tileFlat
				continue
			}
			d0 := tileDist(a, b, xform{1, 0, 0}, x0, y0)
			// A slow move changes a tile little: it is carried when the
			// move fits it clearly better than standing still, or barely
			// moves it (the middle of a push-in) and fits it still. A tile
			// the move would smear while it holds (a fixed title over
			// cards settling) is no part of the move.
			if moved {
				sx, sy := shiftAt(t, x0, y0)
				if dT := tileDist(a, b, t, x0, y0); dT <= tileExplain*d0 || d0 < tileStill && (dT < tileCloser*d0 || math.Hypot(sx, sy) < tileBarely && dT < tileStill) {
					k.kind = tileCarried
					k.sx, k.sy = shiftAt(t, x0, y0)
					continue
				}
			}
			if d0 < tileStill {
				k.kind = tileStillK
				continue
			}
			own, d := tileSearch(a, b, x0, y0, xform{1, 0, 0})
			if moved {
				if o2, d2 := tileSearch(a, b, x0, y0, xform{1, t.dx, t.dy}); d2 < d {
					own, d = o2, d2
				}
			}
			if d <= tileExplain*d0 && math.Hypot(own.dx, own.dy) >= 0.25 {
				k.kind, k.sx, k.sy = tileMoving, own.dx, own.dy
				continue
			}
			k.kind = tileChanged
			if moved && partStill(a, b, t, x0, y0) {
				k.kind = tileStillK
			}
		}
	}
	return out
}

// partStill says whether a quarter of the tile at x0, y0 with detail holds
// still while the frame moves by t: a fixed headline over cards sliding
// under it within one tile.
func partStill(a, b []float64, t xform, x0, y0 int) bool {
	const qw, qh = tileW / 2, tileH / 2
	for _, q := range [][2]int{{0, 0}, {qw, 0}, {0, qh}, {qw, qh}} {
		x, y := x0+q[0], y0+q[1]
		if boxTexture(a, x, y, qw, qh) < tileTexture || boxTexture(b, x, y, qw, qh) < tileTexture {
			continue
		}
		// Holding still says something only where the move would have
		// shifted the quarter (not the middle of a slow push-in).
		cx, cy := float64(x)+qw/2.0-rgbW/2.0, float64(y)+qh/2.0-rgbH/2.0
		if math.Hypot((t.s-1)*cx+t.dx, (t.s-1)*cy+t.dy) < tileBarely {
			continue
		}
		if d0 := boxDist(a, b, xform{1, 0, 0}, x, y, qw, qh); d0 < tileStill && boxDist(a, b, t, x, y, qw, qh) > d0 {
			return true
		}
	}
	return false
}

// shiftAt is the shift move t gives the centre of the tile at x0, y0.
func shiftAt(t xform, x0, y0 int) (float64, float64) {
	cx := float64(x0) + tileW/2.0 - rgbW/2.0
	cy := float64(y0) + tileH/2.0 - rgbH/2.0
	return (t.s-1)*cx + t.dx, (t.s-1)*cy + t.dy
}

// tileSearch finds the shift near c that best carries frame a onto the tile
// of b at x0, y0: whole pixels within tileReach, then quarter pixels.
func tileSearch(a, b []float64, x0, y0 int, c xform) (xform, float64) {
	best, bt := math.Inf(1), c
	try := func(cx, cy, reach, step float64) {
		for dx := cx - reach; dx <= cx+reach+1e-9; dx += step {
			for dy := cy - reach; dy <= cy+reach+1e-9; dy += step {
				t := xform{1, dx, dy}
				if d := tileDist(a, b, t, x0, y0); d < best {
					best, bt = d, t
				}
			}
		}
	}
	try(c.dx, c.dy, tileReach, 1)
	try(bt.dx, bt.dy, 0.75, 0.25)
	return bt, best
}

// tileDist is warpDist over one tile of b: the mean |b(p) - a(t(p))| over
// the tile's pixels that t keeps inside a, +Inf when under half of them.
func tileDist(a, b []float64, t xform, x0, y0 int) float64 {
	return boxDist(a, b, t, x0, y0, tileW, tileH)
}

// boxDist is tileDist over the bw x bh box at x0, y0.
func boxDist(a, b []float64, t xform, x0, y0, bw, bh int) float64 {
	const w, h = rgbW, rgbH
	sum, n := 0.0, 0
	for y := y0; y < y0+bh; y++ {
		ay := (float64(y)+0.5-h/2)*t.s + h/2 + t.dy - 0.5
		if ay < 0 || ay > h-1 {
			continue
		}
		yy := int(ay)
		y1, fy := min(yy+1, h-1), ay-float64(yy)
		for x := x0; x < x0+bw; x++ {
			ax := (float64(x)+0.5-w/2)*t.s + w/2 + t.dx - 0.5
			if ax < 0 || ax > w-1 {
				continue
			}
			xx := int(ax)
			x1, fx := min(xx+1, w-1), ax-float64(xx)
			v := (a[yy*w+xx]*(1-fx)+a[yy*w+x1]*fx)*(1-fy) + (a[y1*w+xx]*(1-fx)+a[y1*w+x1]*fx)*fy
			sum += math.Abs(b[y*w+x] - v)
			n++
		}
	}
	if n*2 < bw*bh {
		return math.Inf(1)
	}
	return sum / float64(n)
}

// texture is the mean |luma gradient| over the tile at x0, y0.
func texture(f []float64, x0, y0 int) float64 { return boxTexture(f, x0, y0, tileW, tileH) }

// boxTexture is texture over the bw x bh box at x0, y0.
func boxTexture(f []float64, x0, y0, bw, bh int) float64 {
	s, n := 0.0, 0
	for y := y0; y < y0+bh; y++ {
		for x := x0; x < x0+bw; x++ {
			if x+1 < rgbW {
				s += math.Abs(f[y*rgbW+x+1] - f[y*rgbW+x])
				n++
			}
			if y+1 < rgbH {
				s += math.Abs(f[(y+1)*rgbW+x] - f[y*rgbW+x])
				n++
			}
		}
	}
	return s / float64(max(1, n))
}

// tileName is where tile i sits in the frame, in words.
func tileName(i int) string {
	tx, ty := i%tilesX, i/tilesX
	row := []string{"top", "middle", "bottom"}[ty]
	switch tx {
	case 0:
		return row + "-left"
	case tilesX - 1:
		return row + "-right"
	}
	return row + "-centre"
}

// regionShapes are the named parts of the frame, by tile.
var regionShapes = []struct {
	name string
	ok   func(tx, ty int) bool
}{
	{"left half", func(tx, _ int) bool { return tx < tilesX/2 }},
	{"right half", func(tx, _ int) bool { return tx >= tilesX/2 }},
	{"top row", func(_, ty int) bool { return ty == 0 }},
	{"bottom row", func(_, ty int) bool { return ty == tilesY-1 }},
	{"top two rows", func(_, ty int) bool { return ty < 2 }},
	{"bottom two rows", func(_, ty int) bool { return ty >= 1 }},
	{"left column", func(tx, _ int) bool { return tx == 0 }},
	{"right column", func(tx, _ int) bool { return tx == tilesX-1 }},
	{"left and right columns", func(tx, _ int) bool { return tx == 0 || tx == tilesX-1 }},
	{"middle columns", func(tx, _ int) bool { return tx > 0 && tx < tilesX-1 }},
	{"top right", func(tx, ty int) bool { return tx >= tilesX/2 && ty < 2 }},
	{"top left", func(tx, ty int) bool { return tx < tilesX/2 && ty < 2 }},
	{"bottom right", func(tx, ty int) bool { return tx >= tilesX/2 && ty >= 1 }},
	{"bottom left", func(tx, ty int) bool { return tx < tilesX/2 && ty >= 1 }},
}

// regionNames names the part of the frame the tiles in set (in order) make
// up: a half or whole rows or columns when they fill one ("the top row",
// "the left half"), else each tile's place.
func regionNames(set []int) string {
	in := map[int]bool{}
	for _, i := range set {
		in[i] = true
	}
	full := func(ok func(tx, ty int) bool) bool {
		n := 0
		for i := range tilesX * tilesY {
			if ok(i%tilesX, i/tilesX) {
				if !in[i] {
					return false
				}
				n++
			}
		}
		return n == len(set)
	}
	for _, p := range regionShapes {
		if full(p.ok) {
			return p.name
		}
	}
	var names []string
	for _, i := range set {
		n := tileName(i)
		if len(names) == 0 || names[len(names)-1] != n {
			names = append(names, n)
		}
	}
	return strings.Join(names, ", ")
}

// layerWay names how a moving layer goes from its tiles' summed shifts and
// where they sit: the way the picture moves when the shifts agree, else
// whether it grows or shrinks (shifts pointing out from its middle or in).
func layerWay(tiles []int, sx, sy []float64) string {
	var mx, my, path, cx, cy float64
	for k, i := range tiles {
		mx += sx[k]
		my += sy[k]
		path += math.Hypot(sx[k], sy[k])
		cx += float64(i%tilesX) * tileW
		cy += float64(i/tilesX) * tileH
	}
	n := float64(len(tiles))
	if n == 0 || path == 0 {
		return "changes"
	}
	if math.Hypot(mx, my) >= 0.5*path {
		f := moveFacts{sx: mx, sy: my}
		return "moves " + f.direction()
	}
	cx, cy = cx/n, cy/n
	div := 0.0
	for k, i := range tiles {
		// The picture moves by minus the shift; out from the middle is growing.
		div += -sx[k]*(float64(i%tilesX)*tileW-cx) - sy[k]*(float64(i/tilesX)*tileH-cy)
	}
	if div > 0 {
		return "grows"
	}
	if div < 0 {
		return "shrinks"
	}
	return "changes"
}

// tileCounts counts kinds over fits.
func tileCounts(fits [tilesX * tilesY]tileFit) (c [5]int) {
	for _, f := range fits {
		c[f.kind]++
	}
	return c
}

func (f tileFit) String() string { return fmt.Sprintf("%d(%.1f,%.1f)", f.kind, f.sx, f.sy) }

// regionDist is warpDist over the tiles in mask: the mean |b(p) - a(t(p))|
// over their pixels that t keeps inside a, +Inf when under half of them.
func regionDist(a, b []float64, t xform, mask [tilesX * tilesY]bool) float64 {
	sum, n, all := 0.0, 0, 0
	for i, on := range mask {
		if !on {
			continue
		}
		x0, y0 := (i%tilesX)*tileW, (i/tilesX)*tileH
		all += tileW * tileH
		for y := y0; y < y0+tileH; y++ {
			ay := (float64(y)+0.5-rgbH/2)*t.s + rgbH/2 + t.dy - 0.5
			if ay < 0 || ay > rgbH-1 {
				continue
			}
			yy := int(ay)
			y1, fy := min(yy+1, rgbH-1), ay-float64(yy)
			for x := x0; x < x0+tileW; x++ {
				ax := (float64(x)+0.5-rgbW/2)*t.s + rgbW/2 + t.dx - 0.5
				if ax < 0 || ax > rgbW-1 {
					continue
				}
				xx := int(ax)
				x1, fx := min(xx+1, rgbW-1), ax-float64(xx)
				v := (a[yy*rgbW+xx]*(1-fx)+a[yy*rgbW+x1]*fx)*(1-fy) + (a[y1*rgbW+xx]*(1-fx)+a[y1*rgbW+x1]*fx)*fy
				sum += math.Abs(b[y*rgbW+x] - v)
				n++
			}
		}
	}
	if all == 0 || n*2 < all {
		return math.Inf(1)
	}
	return sum / float64(n)
}

// regionSearch finds the scale and shift that best carry frame a onto the
// tiles of b in mask: scale within ±regionScale, shift within ±moveStepX,
// ±moveStepY px, then finer around the best.
func regionSearch(a, b []float64, mask [tilesX * tilesY]bool) (xform, float64) {
	best, bt := math.Inf(1), xform{1, 0, 0}
	try := func(c xform, rs, rx, ry, step float64) {
		for ks := -4; ks <= 4; ks++ {
			s := c.s * (1 + rs*float64(ks)/4)
			for dx := c.dx - rx; dx <= c.dx+rx+1e-9; dx += step {
				for dy := c.dy - ry; dy <= c.dy+ry+1e-9; dy += step {
					t := xform{s, dx, dy}
					if d := regionDist(a, b, t, mask); d < best {
						best, bt = d, t
					}
				}
			}
		}
	}
	try(bt, regionScale, moveStepX, moveStepY, 1)
	try(bt, regionScale/4, 1, 1, 0.25)
	return bt, best
}

const regionScale = 0.3

// regionCandidates are the parts of the frame a region move is looked for
// in: the left and right halves, the top and bottom two thirds.
func regionCandidates() [][tilesX * tilesY]bool {
	var out [][tilesX * tilesY]bool
	for _, in := range []func(tx, ty int) bool{
		func(tx, _ int) bool { return tx < tilesX/2 },
		func(tx, _ int) bool { return tx >= tilesX/2 },
		func(_, ty int) bool { return ty < 2 },
		func(_, ty int) bool { return ty >= 1 },
	} {
		var m [tilesX * tilesY]bool
		for i := range m {
			m[i] = in(i%tilesX, i/tilesX)
		}
		out = append(out, m)
	}
	return out
}

// A change is a scale of part of the frame (ours) when, in one of the
// regionCandidates, the scale-and-shift fit of that part alone (see
// regionSearch), frame by frame, explains regionExplains of its change and
// regionLead more of it than the whole frame's move does, and scales: at
// least regionAgree of the steps where it changes scale by more than
// stepScaled, by regionScaleMin or more in all (each step's scale counted
// whichever way it goes, so a window shrinking away and the next one growing
// count together). Measured on Codex: its window swaps by scale fit the
// right half 0.87-0.88 a frame with 40-80% explained while the left holds;
// as its phone shrinks and a panel grows (16.1-16.4 s) each half explains
// 30-70% of its own change, the whole frame 6%.
const (
	regionExplains = 0.35
	regionLead     = 0.15
	regionAgree    = 0.6
	regionScaleMin = 1.15
	regionOther    = 0.25
)

// regionWords are the regionCandidates' names, in their order.
var regionWords = []string{"left half", "right half", "top two rows", "bottom two rows"}

// scaleFacts is how one part of the frame scales over a change.
type scaleFacts struct {
	region    int
	tiles     [tilesX * tilesY]bool // the tiles of it that changed
	shrink    float64               // the steps' log scales above 0 summed: the part shrinking
	grow      float64               // the steps' -log scales above 0 summed: growing
	explained float64
	leads     bool // it explains enough of its change to be the part named first
}

func (f scaleFacts) path() float64 { return f.shrink + f.grow }

// name is where the part that changed sits: a half or rows or columns when
// its tiles fill one (see regionNames), else the candidate it was found in.
func (f scaleFacts) name() string {
	var set []int
	for i, on := range f.tiles {
		if on {
			set = append(set, i)
		}
	}
	if n := regionNames(set); !strings.Contains(n, ",") && !strings.Contains(n, "-") {
		return "the " + n
	}
	// The named part it overlaps most.
	best, most := regionWords[f.region], 0.0
	for _, sh := range regionShapes {
		in, union := 0, 0
		for i := range f.tiles {
			on := sh.ok(i%tilesX, i/tilesX)
			if on && f.tiles[i] {
				in++
			}
			if on || f.tiles[i] {
				union++
			}
		}
		if j := float64(in) / float64(max(1, union)); j > most {
			best, most = sh.name, j
		}
	}
	return "mostly the " + best
}

// way says how the part scales: "shrinks" or "grows" when one way carries
// all but regionOther of its scaling, else both.
func (f scaleFacts) way() string {
	switch {
	case f.grow <= regionOther*f.path():
		return "shrinks"
	case f.shrink <= regionOther*f.path():
		return "grows"
	}
	// Which comes first is not told reliably at this size.
	return "shrinks and grows in turn (a swap by scale)"
}

// regionScale looks for part of the frame scaling over the change from
// frame a to e, against the whole frame's move explaining whole of it. It
// returns the part that scales best and, when the opposite part scales the
// other way, that one too.
func (m *Measure) regionScale(a, e int, whole float64) (best scaleFacts, other *scaleFacts, ok bool) {
	var found []scaleFacts
	for r, mask := range regionCandidates() {
		f := scaleFacts{region: r}
		var d, d0 float64
		changing, scaling := 0, 0
		for k := m.clamp(a); k < m.clamp(e); k++ {
			fa, fb := m.channels(k, true), m.channels(k+1, true)
			// Only the tiles of the part that change: a still tile beside a
			// scaling window is no part of the move.
			var part [tilesX * tilesY]bool
			any := false
			for i, on := range mask {
				if on && tileDist(fa, fb, xform{1, 0, 0}, (i%tilesX)*tileW, (i/tilesX)*tileH) >= tileStill {
					part[i], any = true, true
				}
			}
			if !any {
				continue
			}
			id := regionDist(fa, fb, xform{1, 0, 0}, part)
			if math.IsInf(id, 1) {
				continue
			}
			changing++
			for i := range part {
				f.tiles[i] = f.tiles[i] || part[i]
			}
			t, dt := regionSearch(fa, fb, part)
			d += min(dt, id)
			d0 += id
			switch ls := math.Log(t.s); {
			case ls > stepScaled:
				scaling++
				f.shrink += ls
			case ls < -stepScaled:
				scaling++
				f.grow -= ls
			}
		}
		if changing == 0 || d0 == 0 {
			continue
		}
		f.explained = 1 - d/d0
		// A part that scales: its own fit beats the whole frame's, mostly by
		// scaling, by regionScaleMin or more. To lead, it must also explain
		// regionExplains of its change; the opposite part, beside one that
		// leads, needn't (a phone shrinking a little as the panel beside it
		// grows is partly covered by it).
		if f.explained >= whole+regionLead && float64(scaling) >= regionAgree*float64(changing) && math.Exp(f.path()) >= regionScaleMin {
			f.leads = f.explained >= regionExplains
			found = append(found, f)
		}
	}
	bi := -1
	for i, f := range found {
		if f.leads && (bi < 0 || f.explained*f.path() > found[bi].explained*found[bi].path()) {
			bi = i
		}
	}
	if bi < 0 {
		return scaleFacts{}, nil, false
	}
	best = found[bi]
	for i, f := range found {
		// The opposite part, scaling the other way.
		if i != bi && apart(f.region, best.region) && (f.way() == "shrinks") != (best.way() == "shrinks") &&
			strings.HasSuffix(f.way(), "s") && strings.HasSuffix(best.way(), "s") {
			o := f
			other = &o
			break
		}
	}
	return best, other, true
}

// apart says whether candidate regions i and j are opposite halves.
func apart(i, j int) bool { return i/2 == j/2 && i != j }
