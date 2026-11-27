package bd

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
)

// Timing warnings: onsets dated at the first still a field happens to cite,
// and changing text quoted from an early still.

// onsetPhrase is a time written as when something starts: "from X s",
// "by X s" or "appears at X s" (and arrives, lands, enters, shows, comes
// in, is on screen at). "from X s to Y s" is a span, not an onset.
var onsetPhrase = regexp.MustCompile(`(?i)\b(?:from|by|(?:appears?|arrives?|lands?|enters?|shows?|comes in|is on screen|on screen) at)\s+(\d+(?:\.\d+)?)\s*s\b(\s*(?:to|until|–|-)\s*\d)?`)

// field is a part of the draft with its own text and `at`.
type field struct {
	path string
	text string
	at   []float64
}

func fields(d Draft) []field {
	b := d.Breakdown
	out := []field{
		{"breakdown.structure.note", b.Structure.Note, b.Structure.At},
		{"breakdown.hook.onScreen", b.Hook.OnScreen, b.Hook.At},
		{"breakdown.hook.whyItHolds", b.Hook.WhyItHolds, b.Hook.At},
	}
	for i, bt := range b.Beats {
		out = append(out, field{fmt.Sprintf("breakdown.beats[%d].shot", i), bt.Shot, bt.At})
	}
	out = append(out,
		field{"breakdown.typeTreatment.description", b.TypeTreatment.Description, b.TypeTreatment.At},
		field{"breakdown.colourAndGround.description", b.ColourAndGround.Description, b.ColourAndGround.At},
		field{"breakdown.endCard.description", b.EndCard.Description, b.EndCard.At})
	for i, x := range b.Borrow {
		out = append(out, field{fmt.Sprintf("breakdown.borrow[%d].idea", i), x.Idea, x.At})
	}
	return out
}

// sceneSpan is the measured scene holding t: from its start to the next
// scene's start.
func (r Rules) sceneSpan(t float64) (float64, float64) {
	from, to := 0.0, r.Duration
	for _, s := range r.SceneChanges {
		if s.Start <= t+1e-6 {
			from = s.Start
		} else {
			to = s.Start
			break
		}
	}
	return from, to
}

// lateOnsets warns when a field dates an onset at the earliest still it
// cites while a citable still earlier in the same scene goes uncited: the
// thing may already show there.
func lateOnsets(d Draft, r Rules) []Problem {
	ws := []Problem{}
	for _, f := range fields(d) {
		if len(f.at) == 0 {
			continue
		}
		first := math.Inf(1)
		for _, t := range f.at {
			first = math.Min(first, t)
		}
		for _, m := range onsetPhrase.FindAllStringSubmatch(f.text, -1) {
			x, err := strconv.ParseFloat(m[1], 64)
			if err != nil || m[2] != "" || math.Abs(x-first) > AtTolerance+1e-9 {
				continue
			}
			from, _ := r.sceneSpan(x)
			a := -1.0
			for _, fr := range r.Frames {
				if fr >= from-1e-6 && fr < x-AtTolerance && !cites(f.at, fr) {
					a = math.Max(a, fr)
				}
			}
			if a < 0 {
				continue
			}
			ws = append(ws, Problem{Path: f.path, Message: fmt.Sprintf(
				"dates an onset (%q) at %s s, the earliest still it cites, but the still at %s s, earlier in the same scene, isn't cited: "+
					"open it. If it already shows the thing, cite the earliest still that does; if not, write \"between %s and %s s\" and cite both.",
				m[0], secs(x), secs(a), secs(a), secs(x))})
			break
		}
	}
	return ws
}

func cites(at []float64, t float64) bool {
	for _, x := range at {
		if math.Abs(x-t) <= AtTolerance+1e-9 {
			return true
		}
	}
	return false
}

// earlyQuotes warns when a beat quoting text cites a still inside a changing
// stretch but not the stretch's last still in the beat: the text may have
// changed since, and is quoted at its last legible state.
func earlyQuotes(d Draft, r Rules) []Problem {
	ws := []Problem{}
	for i, b := range d.Breakdown.Beats {
		if b.OnScreenText == nil {
			continue
		}
		for _, c := range r.Changing {
			last := -1.0
			for _, fr := range r.Frames {
				if fr >= c.From-1e-6 && fr <= c.To+1e-6 && fr >= b.StartSeconds-1e-6 && fr <= b.EndSeconds+1e-6 {
					last = math.Max(last, fr)
				}
			}
			cited := -1.0
			for _, t := range b.At {
				if t >= c.From-1e-6 && t <= c.To+1e-6 {
					cited = math.Max(cited, t)
				}
			}
			if cited < 0 || last < 0 || cited >= last-AtTolerance {
				continue
			}
			ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.beats[%d].onScreenText", i), Message: fmt.Sprintf(
				"quotes text in the changing stretch %s–%s s (things arrive there between stills) citing %s s, but the stretch's last still is %s s: "+
					"changing text is quoted at its last legible state. Open the stills after %s s up to %s s and quote the text from the last one where it can be read, citing that still.",
				secs(c.From), secs(c.To), secs(cited), secs(last), secs(cited), secs(last))})
			break
		}
	}
	return ws
}

// beforeStart says whether t is the nearest citable frame before start: a
// beat may cite it, as the "absent at a" still of a "between a and b"
// claim.
func (c *checker) beforeStart(t, start float64) bool {
	nearest := -1.0
	for _, f := range c.frames {
		if f < start-0.0005 {
			nearest = f
		}
	}
	return nearest >= 0 && math.Abs(t-nearest) <= AtTolerance+1e-9
}
