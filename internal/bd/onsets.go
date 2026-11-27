package bd

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Timing checks: onsets dated after a still that already shows the thing
// (errors), and changing text quoted from an early still (a warning).

// onsetPhrase is a time written as when something starts: "from X s",
// "by X s" or "appears at X s" (and arrives, lands, enters, shows, comes
// in, is on screen at), with a word between allowed ("appears earlier,
// at X s"). "from X s to Y s" is a span, not an onset.
var onsetPhrase = regexp.MustCompile(`(?i)\b(from|by|(?:appears?|arrives?|lands?|enters?|shows?|comes in|is on screen|on screen)(?:\s+\w+)?,?\s+at)\s+(\d+(?:\.\d+)?)\s*s\b(\s*(?:(?:to|until|and|–|-)\s*\d|(?:to|until) the end))?`)

// absence words in the clause before an onset phrase make it an absence
// ("no label is on screen at"), not an onset.
var absence = regexp.MustCompile(`(?i)\b(no|not|never|nothing|none)\b`)

// measuredWords in a sentence make its times measured ones (a silence, a
// camera row), not when a thing seen in a still came.
var measuredWords = regexp.MustCompile(`(?i)\b(silences?|sound|audio|music|hits?|tempo|table)\b`)

// clauseBefore is the clause of s before byte offset i: back to the last
// comma, semicolon or colon.
func clauseBefore(s string, i int) string {
	return s[strings.LastIndexAny(s[:i], ",;:")+1 : i]
}

// ByWindow is how close before a "by t" a cited still must lie: "by t"
// says the thing is there at t, and a still within this much before it
// shows when it came.
const ByWindow = 0.5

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

// between is "between a and b" (or "a–b") naming the time b: the sentence
// brackets the onset at b itself.
func between(sentence string, b float64) bool {
	re := regexp.MustCompile(`(?i)between\s+\d+(?:\.\d+)?\s*s?\s*and\s+(\d+(?:\.\d+)?)`)
	for _, m := range re.FindAllStringSubmatch(sentence, -1) {
		if v, err := strconv.ParseFloat(m[1], 64); err == nil && math.Abs(v-b) <= AtTolerance+1e-9 {
			return true
		}
	}
	return false
}

// lateOnsets are the onsets a field dates after a still that may already
// show the thing: "from X s", "appears at X s", "by X s" and the like,
// where the still just before X in the same scene (sampled or fetched) is
// not cited by the field, unless the sentence says "between a and X": an
// error (see onsetChecks).
func lateOnsets(d Draft, r Rules) []Problem { e, _ := onsetChecks(d, r); return e }

// looseBys warns on a "by t" bracketed only loosely: its field cites an
// earlier still of the scene, but none in the ByWindow before t, so the
// thing may have come well before t (see onsetChecks).
func looseBys(d Draft, r Rules) []Problem { _, w := onsetChecks(d, r); return w }

// onsetChecks are the onset errors (an onset whose field cites no still of
// its scene before it while one exists: unbracketed) and the "by t"
// warnings (bracketed, but by no cited still within ByWindow before t).
func onsetChecks(d Draft, r Rules) (ps, ws []Problem) {
	ps, ws = []Problem{}, []Problem{}
	frames := slices.Sorted(slices.Values(r.Frames))
	for _, f := range fields(d) {
	sentences:
		for _, s := range Sentences(f.text) {
			if measuredWords.MatchString(s) {
				continue
			}
			for _, ix := range onsetPhrase.FindAllStringSubmatchIndex(s, -1) {
				m := make([]string, 4)
				for k := range m {
					if ix[2*k] >= 0 {
						m[k] = s[ix[2*k]:ix[2*k+1]]
					}
				}
				x, err := strconv.ParseFloat(m[2], 64)
				if err != nil || m[3] != "" || between(s, x) || absence.MatchString(clauseBefore(s, ix[0])) {
					continue
				}
				from, _ := r.sceneSpan(x)
				from -= AtTolerance // a scene's first still may sit a hair before its measured start
				// The field shows how the thing came only when it cites a still
				// of the scene before x.
				earlier := slices.ContainsFunc(f.at, func(t float64) bool { return t >= from && t < x-AtTolerance })
				a := -1.0 // the still just before x in its scene
				for _, fr := range frames {
					if fr >= from && fr < x-AtTolerance {
						a = fr
					}
				}
				if a >= 0 && !earlier {
					ps = append(ps, Problem{Path: f.path, Message: fmt.Sprintf(
						"dates an onset (%q) at %s s, but the still at %s s, just before it in the same scene, isn't cited here: the thing may already show there. "+
							"Open it: if it shows the thing, date the onset at the earliest still that does and cite it; if not, write \"between %s and %s s\" and cite both.",
						m[0], secs(x), secs(a), secs(a), secs(x))})
					continue sentences
				}
				if strings.EqualFold(m[1], "by") && from < x-ByWindow &&
					!slices.ContainsFunc(f.at, func(t float64) bool { return t >= x-ByWindow-AtTolerance && t < x-AtTolerance && t >= from }) {
					ws = append(ws, Problem{Path: f.path, Message: fmt.Sprintf(
						"says %q, but cites no still in the %g s before %s s: the thing may have come well before. "+
							"Fetch a still just before it (retake-video frames <film> <scene> --from %s --to %s), find the first that shows the thing, and date it there, or write \"between a and %s s\" citing the still without it.",
						m[0], ByWindow, secs(x), secs(max(from, x-ByWindow)), secs(x), secs(x))})
					continue sentences
				}
			}
		}
	}
	return ps, ws
}

func cites(at []float64, t float64) bool {
	for _, x := range at {
		if math.Abs(x-t) <= AtTolerance+1e-9 {
			return true
		}
	}
	return false
}

// citedAnywhere are every time the draft cites, in any field.
func citedAnywhere(d Draft) []float64 {
	b := d.Breakdown
	out := slices.Concat(b.Structure.At, b.Hook.At, b.TypeTreatment.At, b.ColourAndGround.At, b.EndCard.At)
	for _, bt := range b.Beats {
		out = append(out, bt.At...)
	}
	for _, x := range b.Borrow {
		out = append(out, x.At...)
	}
	return out
}

// earlyQuotes warns when a beat quoting text cites a still inside a
// changing stretch while a later still of the stretch, inside the beat or
// on its end (the next beat's first still), is cited nowhere in the draft:
// the text may have changed since, and is quoted at its last legible state.
// A later still cited anywhere (the next beat's first included) means the
// run has looked at it.
func earlyQuotes(d Draft, r Rules) []Problem {
	ws := []Problem{}
	cited := citedAnywhere(d)
	for i, b := range d.Breakdown.Beats {
		if b.OnScreenText == nil {
			continue
		}
		for _, c := range r.Changing {
			in := func(t float64) bool {
				return t >= c.From-1e-6 && t <= c.To+1e-6 && t >= b.StartSeconds-1e-6 && t <= b.EndSeconds+1e-6
			}
			quoted := -1.0
			for _, t := range b.At {
				if in(t) {
					quoted = math.Max(quoted, t)
				}
			}
			if quoted < 0 {
				continue
			}
			// The latest still of the stretch after it that the draft cites
			// nowhere, with no cited still of the beat's scene after it (inside
			// the stretch or past its end, up to the beat's end).
			last, seen := -1.0, quoted
			from, to := r.sceneSpan(quoted)
			for _, fr := range r.Frames {
				if fr <= quoted+AtTolerance {
					continue
				}
				if in(fr) && !cites(cited, fr) {
					last = math.Max(last, fr)
				}
				if cites(cited, fr) && fr <= b.EndSeconds+1e-6 && fr >= from-AtTolerance && fr < to-AtTolerance {
					seen = math.Max(seen, fr)
				}
			}
			if last < 0 || last < seen {
				continue
			}
			ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.beats[%d].onScreenText", i), Message: fmt.Sprintf(
				"quotes text in the changing stretch %s–%s s (things arrive there between stills) citing %s s, but the later still at %s s in this beat is cited nowhere: "+
					"changing text is quoted at its last legible state. Open the stills after %s s up to %s s: if the text has changed, quote it from the last one where it can be read and cite that still; "+
					"if it is unchanged or gone, cite %s s in this beat anyway (the next beat's first still may be cited by this one for this).",
				secs(c.From), secs(c.To), secs(quoted), secs(last), secs(quoted), secs(last), secs(last))})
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

// parkedPhrases are how an uncertainty entry parks text a run could read
// with a look crop.
var parkedPhrases = regexp.MustCompile(`(?i)\b(not (?:transcribed|quoted|read)|untranscribed|unquoted|too (?:small|soft|fine|tiny) (?:to (?:read|quote|transcribe))|was not quoted|were not quoted|left unquoted)\b`)

// parkedText warns on uncertainty entries that park text as not
// transcribed: small text is read with a look crop at full resolution and
// quoted.
func parkedText(d Draft) []Problem {
	ws := []Problem{}
	for i, u := range d.Breakdown.Uncertainty {
		m := parkedPhrases.FindString(u)
		if m == "" {
			continue
		}
		ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.uncertainty[%d]", i), Message: fmt.Sprintf(
			"parks text as %q: text a cited still shows is quoted, not parked. Crop it with retake-video look <film> <seconds> --crop x,y,w,h (full resolution) on that still and quote it in its beat's onScreenText; "+
				"keep it here only if the look crop can't be read either, and then name that crop.", m)})
	}
	return ws
}
