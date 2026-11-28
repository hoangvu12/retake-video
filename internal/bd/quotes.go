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
// on a still of its final state, where its text goes, and a long one on a
// look crop.

// LastStillSpan is how close before its scene ends at a cut a still must be
// for a quote marked unfinished to stand on it: the text's final state.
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
	// A note saying only that the frame's edge cuts the text off ("cut off at
	// the frame edge") is about where it sits, not about it typing.
	typingNote = regexp.MustCompile(`(?i)\b(typing|typed on|partial(?:ly)?|incomplete|mid[- ]word)\b`)
	edgeNote   = regexp.MustCompile(`(?i)\b(edges?|frame|crop(?:ped)?|border|margin|left|right|top|bottom)\b`)
)

func unfinished(quote string) bool {
	if unfinishedPhrase.MatchString(quote) {
		return true
	}
	for _, m := range bracketNote.FindAllStringSubmatch(quote, -1) {
		if unfinishedNote.MatchString(m[1]) && (typingNote.MatchString(m[1]) || !edgeNote.MatchString(m[1])) {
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

// lastStill is where a beat's text goes, in the scene its latest cited still
// lies in (a still inside a dissolve or fade into the next scene counts as
// the scene it leaves): from..last is the span a still of its final state
// lies in, within the beat. At a cut, that is the last LastStillSpan of the
// scene, to its last frame. Through a dissolve, fade or other change out of
// the scene (Through, its kind), the text may go on changing into it and
// fades as it goes: the span runs from the change's start to its end, and
// the text's final state is on the last still where it still reads.
type lastStill struct {
	scene      int
	from, last float64
	through    string
	plain      float64 // the change's plain-ground still (0: none)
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
	// A still inside the change into scene k belongs to the scene it leaves.
	if tr := scenes[k].Transition; k > 0 && tr != nil && tr.Kind != "cut" && t <= tr.To+0.0005 {
		k--
	}
	s := scenes[k]
	if k+1 < len(scenes) {
		if tr := scenes[k+1].Transition; tr != nil && tr.Kind != "cut" && tr.From > s.Start && tr.From < s.End && bt.EndSeconds >= tr.From-0.0005 {
			return lastStill{scene: s.Index, from: tr.From, last: min(max(tr.To, s.End), bt.EndSeconds), through: tr.Kind, plain: tr.Still}, true
		}
	}
	end := min(s.End, bt.EndSeconds)
	// The scene's last frame; a beat ending inside its scene may cite the
	// still at its own end for its text's last state (the edge rule).
	last := math.Round((end-frame)/frame) * frame
	if end < s.End-0.0005 {
		last = math.Round(end/frame) * frame
	}
	if last < s.Start {
		return lastStill{}, false
	}
	return lastStill{scene: s.Index, from: max(s.Start, end-LastStillSpan), last: last}, true
}

// in says whether a still at t lies in the span a still of the text's final
// state may lie in.
func (ls lastStill) in(t float64) bool { return t >= ls.from-AtTolerance && t <= ls.last+AtTolerance }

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

// throughStills is about how many stills the frames command an unfinished
// quote's error names fetches through a dissolve or fade.
const throughStills = 20

// throughStep is the step for those stills: a whole number of frames, one
// at least.
func throughStep(ls lastStill, frame float64) float64 {
	return frame * max(1, math.Round((ls.last-ls.from)/throughStills/frame))
}

// halfTyped fails a quote marked unfinished whose beat cites no still in the
// span where its text goes (see endOfText): the quote is the text's final
// state, read on that still.
func halfTyped(d Draft, r Rules) []Problem {
	ps := []Problem{}
	scenes := filmScenes(r)
	for i, bt := range d.Breakdown.Beats {
		for _, q := range quotes(bt) {
			if !unfinished(q) {
				continue
			}
			ls, ok := endOfText(bt, scenes, r.Frame)
			if !ok || slices.ContainsFunc(bt.At, ls.in) {
				continue
			}
			var msg string
			var have []string
			for _, t := range slices.Sorted(slices.Values(r.Frames)) {
				if ls.in(t) && !slices.Contains(have, secs(t)) {
					have = append(have, secs(t))
				}
			}
			on := "none yet"
			if len(have) > 0 {
				on = strings.Join(have, ", ") + " s"
			}
			if ls.through != "" {
				plain := ""
				if ls.plain > 0 {
					plain = fmt.Sprintf(", plain ground at %s s", secs(ls.plain))
				}
				msg = fmt.Sprintf("%q is marked unfinished, but this beat cites no still of its final state: the text goes through the %s from %s to %s s (scene %d%s), "+
					"and it may keep changing into it, so its final state is on the last still where it still reads. Stills of that span on disk: %s. "+
					"Fetch the stills through it with retake-video frames %s %d --from %s --to %s --step %s, cite the latest where the text still reads, and quote the fullest state those stills show.",
					q, ls.through, secs(ls.from), secs(ls.last), ls.scene, plain, on, r.filmArg(), ls.scene, secs(ls.from), secs(ls.last), stepArg(throughStep(ls, r.Frame)))
			} else {
				msg = fmt.Sprintf("%q is marked unfinished, but this beat cites no still of its final state, from %s to %s s (scene %d), just before the text goes. Stills of that span on disk: %s. "+
					"Cite the latest (or fetch every frame of it with retake-video frames %s %d --from %s --to %s --step %s and cite the last), and quote what it shows, as far as the text has typed there.",
					q, secs(ls.from), secs(ls.last), ls.scene, on, r.filmArg(), ls.scene, secs(ls.from), secs(ls.last), stepArg(r.Frame))
			}
			ps = append(ps, Problem{Path: fmt.Sprintf("breakdown.beats[%d].onScreenText", i), Message: msg})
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
