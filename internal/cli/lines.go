package cli

import (
	"fmt"
	"strings"
)

// A look box may hold several lines of text: rows of ink with empty rows
// between them, or a band of rows with clearly less ink than the lines on
// either side (a glow or a descender filling a narrow gap). Each line's
// height runs from its top to its baseline, the type size; descenders
// below the baseline (g, p, y) are given apart. Measured on Stampede:
// 'CHAPTER1' (15 px) sits 32 px over 'STAMPEDE' (101 px cap height); its
// three-line label '≈ TO 20 / NUCLEAR / PLANTS' has 10 px gaps. Timeless's
// 'Timeless / typeface / family.' lines are 11 and 4 px apart, the
// descenders of one reaching to the ascenders of the next.
const (
	// lineGap, minLine: a row of ink under minLine of the tallest row's
	// height (a dot, an accent, a comma's tail) joins the row beside it
	// when the gap between them is at most its own height or lineGap of
	// that row's; rows of a line's height are lines, however close.
	lineGap = 0.2
	minLine = 0.3
	// speckInk: a small row standing alone whose fullest row holds under
	// this share of the box's fullest (and 3 x contentPx px) is a speck of
	// noise, not a line.
	speckInk = 0.03
	// A descender zone is the bottom rows of a line, from descMin to descMax
	// of its height, holding under descRatio of the ink per row the rows
	// above hold, with the ink dropping by half or more across its top edge.
	descMin, descMax, descRatio = 0.12, 0.4, 0.45
	// Touching lines (see splitTouching).
	valley, thinValley, minPart = 0.1, 0.12, 0.3
	// localMin, likeLines: a band of rows each holding at most localMin of
	// the fullest row on either side splits lines when the parts are each
	// minPart of the band's height and likeLines of each other's (a capital
	// T's bar over its stem is no line).
	localMin, likeLines = 0.2, 0.5
)

// band is one line's rows in a crop: top to bottom inclusive, base the
// first row below the baseline (bottom+1 when it has no descenders).
type band struct{ top, base, bottom int }

// splitLines splits the rows y0..y1 of a box (rows[y]: pixels standing
// out in row y) into lines of text.
func splitLines(rows []int, y0, y1 int) []band {
	on := func(y int) bool { return rows[y] >= min(contentPx, len(rows)) }
	var bs []band
	for y := y0; y <= y1; y++ {
		if !on(y) {
			continue
		}
		if k := len(bs) - 1; k >= 0 && bs[k].bottom == y-1 {
			bs[k].bottom = y
			continue
		}
		bs = append(bs, band{top: y, bottom: y})
	}
	h := func(b band) int { return b.bottom - b.top + 1 }
	peakOf := func(b band) int {
		p := 0
		for y := b.top; y <= b.bottom; y++ {
			p = max(p, rows[y])
		}
		return p
	}
	tallest, fullest := 0, 0
	for _, b := range bs {
		tallest, fullest = max(tallest, h(b)), max(fullest, peakOf(b))
	}
	small := func(b band) bool { return float64(h(b)) < minLine*float64(tallest) }
	// A small row (a dot, an accent, a comma's tail) joins the row beside it
	// that it sits close to: within its own height, or lineGap of that row's.
	// Rows of a line's height apart are lines, however close.
	for changed := true; changed && len(bs) > 1; {
		changed = false
		for i, b := range bs {
			if !small(b) {
				continue
			}
			best, bestGap := -1, 0
			for _, j := range []int{i - 1, i + 1} {
				if j < 0 || j >= len(bs) {
					continue
				}
				o := bs[j]
				gap := max(o.top-b.bottom, b.top-o.bottom) - 1
				if float64(gap) <= max(float64(h(b)), lineGap*float64(h(o))) && (best < 0 || gap < bestGap) {
					best, bestGap = j, gap
				}
			}
			if best < 0 {
				continue
			}
			lo, hi := min(i, best), max(i, best)
			bs[lo] = band{top: bs[lo].top, bottom: bs[hi].bottom}
			bs = append(bs[:hi], bs[hi+1:]...)
			changed = true
			break
		}
	}
	var out []band
	for _, b := range bs {
		// A small row on its own with barely any ink is a speck, not a line.
		if small(b) && float64(peakOf(b)) < max(3*contentPx, speckInk*float64(fullest)) {
			continue
		}
		out = append(out, splitTouching(rows, b)...)
	}
	for i := range out {
		out[i].base = baseline(rows, out[i])
	}
	return out
}

// splitTouching splits a row of ink where two lines touch: a thin run of
// rows with barely any ink (a comma's tail or a descender reaching the
// line below), under valley of the band's fullest row and at most
// thinValley of its height, between two parts of a line's height each.
func splitTouching(rows []int, b band) []band {
	n := b.bottom - b.top + 1
	peak := 0
	for y := b.top; y <= b.bottom; y++ {
		peak = max(peak, rows[y])
	}
	faint := valley * float64(peak)
	for y := b.top; y <= b.bottom; y++ {
		if float64(rows[y]) >= faint {
			continue
		}
		end := y
		for end+1 <= b.bottom && float64(rows[end+1]) < faint {
			end++
		}
		above, below := y-b.top, b.bottom-end
		if above >= int(minPart*float64(n)) && below >= int(minPart*float64(n)) && end-y+1 <= int(thinValley*float64(n))+1 {
			return append([]band{{top: b.top, bottom: y - 1}}, splitTouching(rows, band{top: end + 1, bottom: b.bottom})...)
		}
		y = end
	}
	return splitValley(rows, b)
}

// splitValley splits a row of ink at a band of rows that is a clear local
// minimum of ink (see localMin): lines a glow or a faint stroke joins.
func splitValley(rows []int, b band) []band {
	n := b.bottom - b.top + 1
	// above[y], below[y]: the fullest row of the band above y and below it.
	above, below := make([]int, n), make([]int, n)
	for y, p := b.top, 0; y <= b.bottom; y++ {
		above[y-b.top], p = p, max(p, rows[y])
	}
	for y, p := b.bottom, 0; y >= b.top; y-- {
		below[y-b.top], p = p, max(p, rows[y])
	}
	low := func(y int) bool {
		return float64(rows[y]) <= localMin*float64(min(above[y-b.top], below[y-b.top]))
	}
	for y := b.top + 1; y < b.bottom; y++ {
		if !low(y) {
			continue
		}
		end := y
		for end+1 < b.bottom && low(end+1) {
			end++
		}
		hA, hB := float64(y-b.top), float64(b.bottom-end)
		if hA >= minPart*float64(n) && hB >= minPart*float64(n) && min(hA, hB) >= likeLines*max(hA, hB) {
			return append([]band{{top: b.top, bottom: y - 1}}, splitTouching(rows, band{top: end + 1, bottom: b.bottom})...)
		}
		y = end
	}
	return []band{b}
}

// baseline finds the first row below a line's baseline: the top of its
// descender zone (see descMin), or bottom+1 when it has none.
func baseline(rows []int, b band) int {
	n := b.bottom - b.top + 1
	mean := func(from, to int) float64 { // rows from..to inclusive
		s := 0
		for y := from; y <= to; y++ {
			s += rows[y]
		}
		return float64(s) / float64(to-from+1)
	}
	best, bestRatio := b.bottom+1, descRatio
	for k := b.bottom + 1 - int(descMax*float64(n)); k <= b.bottom+1-int(descMin*float64(n)+0.999); k++ {
		if k-b.top < 2 || k+1 > b.bottom {
			continue
		}
		above, below := mean(b.top, k-1), mean(k, b.bottom)
		if above == 0 {
			continue
		}
		// The ink drops by half or more across the baseline.
		edge := mean(max(b.top, k-2), k-1) >= 2*mean(k, min(b.bottom, k+1))
		if r := below / above; edge && r < bestRatio {
			best, bestRatio = k, r
		}
	}
	return best
}

// linesNote completes a content box's lines once its clipping is known:
// none when its height is unknown, and a note when it spans more than one
// line or a line has descenders.
func linesNote(c *content) {
	if c.H == nil {
		c.Lines = []textLine{}
		return
	}
	var add []string
	switch {
	case len(c.Lines) > 1:
		hs := make([]string, len(c.Lines))
		for i, l := range c.Lines {
			hs[i] = fmt.Sprintf("%.2f", l.H)
		}
		add = append(add, fmt.Sprintf("the box spans %d lines (rows of ink with gaps between): h is all of them, not a type size; each line's own height is in lines (%s %%), descenders left out", len(c.Lines), strings.Join(hs, ", ")))
	case len(c.Lines) == 1 && c.Lines[0].Descender > 0:
		add = append(add, fmt.Sprintf("the line has descenders reaching %.2f %% below its baseline: its type size is lines[0].h, %.2f %%, descenders left out", c.Lines[0].Descender, c.Lines[0].H))
	}
	if len(add) == 0 {
		return
	}
	if c.Note != "" {
		add = append([]string{c.Note}, add...)
	}
	c.Note = strings.Join(add, "; ")
}
