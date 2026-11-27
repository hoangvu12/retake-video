package cli

import (
	"fmt"
	"strings"
)

// A look box may hold several lines of text: rows of ink with empty rows
// between them. Each line's height runs from its top to its baseline, the
// type size; descenders below the baseline (g, p, y) are given apart.
const (
	// lineGap: a gap between rows of ink splits lines when it is at least
	// this share of the taller row's height (a dot over an i, an accent or
	// the gap inside a colon sits closer).
	lineGap = 0.2
	// minLine: a row of ink under this share of the tallest row's height
	// (a dot, an accent, a comma's tail) belongs to the row nearest it.
	minLine = 0.3
	// A descender zone is the bottom rows of a line, from descMin to descMax
	// of its height, holding under descRatio of the ink per row the rows
	// above hold, with the ink dropping by half or more across its top edge.
	descMin, descMax, descRatio = 0.12, 0.4, 0.45
	// Touching lines (see splitTouching).
	valley, thinValley, minPart = 0.1, 0.12, 0.3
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
	tallest := 0
	for _, b := range bs {
		tallest = max(tallest, h(b))
	}
	// Join small rows and narrow gaps into the rows around them.
	for changed := true; changed && len(bs) > 1; {
		changed = false
		for i := 0; i+1 < len(bs); i++ {
			a, b := bs[i], bs[i+1]
			gap := b.top - a.bottom - 1
			small := float64(min(h(a), h(b))) < minLine*float64(tallest)
			if small || float64(gap) < lineGap*float64(max(h(a), h(b))) {
				bs[i] = band{top: a.top, bottom: b.bottom}
				bs = append(bs[:i+1], bs[i+2:]...)
				changed = true
				break
			}
		}
	}
	var out []band
	for _, b := range bs {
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
