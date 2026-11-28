package bd

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Checks on the quotes of a beat's onScreenText: a half-typed quote stands
// on the last still before its text goes, and a long one on a look crop.

// LastStillSpan is how close before the text goes a still must be for a
// quote marked unfinished to stand on it: the text's final state.
const LastStillSpan = 0.2

// LongQuote is how many words make a quote long: it is read from a look crop
// and compared word by word.
const LongQuote = 12

// unfinishedMark says a quote is marked unfinished: a set phrase anywhere
// ("never completes", "half-typed", "cut off mid-word", "unfinished") or a
// note in brackets saying typing, partial or incomplete ("(typing)").
var (
	unfinishedPhrase = regexp.MustCompile(`(?i)\b(never (?:completes?|finishes|finished|completed)|unfinished|half[- ]typed|mid[- ]word|mid[- ]typing|still typing)\b`)
	bracketNote      = regexp.MustCompile(`[(\[]([^)\]]*)[)\]]`)
	unfinishedNote   = regexp.MustCompile(`(?i)\b(typing|typed on|partial(?:ly)?|incomplete|cut off|truncated)\b`)
)

func unfinished(quote string) bool {
	if unfinishedPhrase.MatchString(quote) {
		return true
	}
	for _, m := range bracketNote.FindAllStringSubmatch(quote, -1) {
		if unfinishedNote.MatchString(m[1]) {
			return true
		}
	}
	return false
}

// quoteWords counts a quote's words, its notes in brackets left out.
func quoteWords(quote string) int {
	return len(strings.Fields(bracketNote.ReplaceAllString(quote, " ")))
}

// quotes are a beat's on-screen texts, as onScreenText joins them.
func quotes(bt Beat) []string {
	if bt.OnScreenText == nil {
		return nil
	}
	return strings.Split(*bt.OnScreenText, "; ")
}

// lastStill is where a beat's text goes: the scene its latest cited still
// lies in, and the last frame before the scene ends at a cut, or before a
// dissolve, fade or other change out of it begins, within the beat; from is
// LastStillSpan before the text goes, where a still of its final state may
// start.
type lastStill struct {
	scene      int
	from, last float64
}

func endOfText(bt Beat, scenes []Scene, frame float64) (lastStill, bool) {
	if len(scenes) == 0 || frame <= 0 {
		return lastStill{}, false
	}
	t := bt.StartSeconds
	if len(bt.At) > 0 {
		t = slices.Max(bt.At)
	}
	k := 0
	for i, s := range scenes {
		if s.Start <= t+0.0005 {
			k = i
		}
	}
	s := scenes[k]
	end := s.End
	if k+1 < len(scenes) {
		if tr := scenes[k+1].Transition; tr != nil && tr.Kind != "cut" && tr.From > s.Start && tr.From < end {
			end = tr.From
		}
	}
	end = min(end, bt.EndSeconds)
	last := math.Round((end-frame)/frame) * frame
	if last < s.Start {
		return lastStill{}, false
	}
	return lastStill{scene: s.Index, from: max(s.Start, end-LastStillSpan), last: last}, true
}

// filmScenes are every scene of the film, the first included, from the
// scene changes after it.
func filmScenes(r Rules) []Scene {
	first := Scene{Index: 1, Start: 0, End: r.Duration}
	if len(r.SceneChanges) > 0 {
		first.End = r.SceneChanges[0].Start
	}
	return append([]Scene{first}, r.SceneChanges...)
}

// stepArg is a frame's length as a --step value.
func stepArg(frame float64) string { return strconv.FormatFloat(frame, 'g', 4, 64) }

// halfTyped fails a quote marked unfinished whose beat cites no still within
// LastStillSpan before its text goes (see endOfText): the quote is the text's
// final state, read on that still.
func halfTyped(d Draft, r Rules) []Problem {
	ps := []Problem{}
	scenes := filmScenes(r)
	for i, bt := range d.Breakdown.Beats {
		for _, q := range quotes(bt) {
			if !unfinished(q) {
				continue
			}
			ls, ok := endOfText(bt, scenes, r.Frame)
			if !ok || slices.ContainsFunc(bt.At, func(t float64) bool { return t >= ls.from-AtTolerance && t <= ls.last+AtTolerance }) {
				continue
			}
			ps = append(ps, Problem{Path: fmt.Sprintf("breakdown.beats[%d].onScreenText", i), Message: fmt.Sprintf(
				"%q is marked unfinished, but this beat cites no still of its final state: the last still before the text goes is at %s s (scene %d). "+
					"Fetch it with retake-video frames %s %d --from %s --to %s --step %s, cite it, and quote what it shows, as far as the text has typed there.",
				q, secs(ls.last), ls.scene, r.filmArg(), ls.scene, secs(ls.from), secs(ls.last), stepArg(r.Frame))})
			break
		}
	}
	return ps
}

// longQuotes warns on a quote of LongQuote words or more whose beat cites no
// look crop: read at 960 px, a long line drops or swaps words.
func longQuotes(d Draft, r Rules) []Problem {
	ws := []Problem{}
	for i, bt := range d.Breakdown.Beats {
		if slices.ContainsFunc(bt.At, func(t float64) bool { return cites(r.Crops, t) }) {
			continue
		}
		for _, q := range quotes(bt) {
			if n := quoteWords(q); n >= LongQuote {
				ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.beats[%d].onScreenText", i), Message: fmt.Sprintf(
					"quotes %d words (%q) with no look crop cited: a long text read at 960 px drops or swaps words. "+
						"Crop it with retake-video look %s <seconds> --crop x,y,w,h on a cited still, cite that still, and compare the quote word by word against the crop.",
					n, q, r.filmArg())})
				break
			}
		}
	}
	return ws
}
