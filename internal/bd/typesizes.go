package bd

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// sizeFigure is a figure in %, such as "6.2 %" or "12%", with what comes
// just before it when it ends a range ("10–90 %").
var sizeFigure = regexp.MustCompile(`(\d\s*[–-]\s*)?(\d+(?:[.,]\d+)?)\s*%`)

// notHeight are words after a figure that make it a width or a place, not
// a height.
var notHeight = regexp.MustCompile(`(?i)^\s*(?:of (?:the )?(?:frame'?s? )?width|wide|across|in from|from the (?:left|right))`)

// shareWords say a size stands for several lines.
var shareWords = regexp.MustCompile(`(?i)\b(all|each|every|both|same)\b`)

var countWords = map[string]int{"two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}

// sharedCount is how many lines a size in sentence s stands for: the
// number it names ("all four title cards"), 2 for "both" or a bare "all",
// "each" or "every", and 1 when it names none of them.
func sharedCount(s string) int {
	if !shareWords.MatchString(s) {
		return 1
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ' ' || r == ',' || r == '(' || r == ')' }) {
		if n, ok := countWords[w]; ok {
			return n
		}
		if n, err := strconv.Atoi(w); err == nil && n >= 2 && n <= 12 {
			return n
		}
	}
	return 2
}

// textLines are the distinct lines of on-screen text, in order.
func textLines(d Draft) []string {
	var lines []string
	for _, b := range d.Breakdown.Beats {
		if b.OnScreenText == nil {
			continue
		}
		for _, l := range strings.Split(*b.OnScreenText, "; ") {
			if l = strings.TrimSpace(l); l != "" && !slices.Contains(lines, l) {
				lines = append(lines, l)
			}
		}
	}
	return lines
}

// heights counts the type treatment's height figures (a figure in %, not a
// width or the end of a range), each for as many lines as its sentence
// says it stands for.
func heights(desc string) int {
	n := 0
	for _, s := range Sentences(desc) {
		var figs []string
		for _, ix := range sizeFigure.FindAllStringSubmatchIndex(s, -1) {
			if ix[2] >= 0 || notHeight.MatchString(s[ix[1]:]) {
				continue
			}
			if f := s[ix[4]:ix[5]]; !slices.Contains(figs, f) {
				figs = append(figs, f)
			}
		}
		if len(figs) == 1 {
			n += sharedCount(s)
		} else {
			n += len(figs)
		}
	}
	return n
}

const sizeHow = "the height of the main line of each kind of text as a %% of the frame's height, measured with look --crop around that one line on a cited still (content.lines[].h: cap height on capitals, \"ascender to baseline\" on mixed case, descenders left out), " +
	"in a sentence that names its kind, e.g. \"The title BIG IRON, cap height 3.1 %%.\" or \"In the phone, the chat bubble 'Hey' is 2.1 %%, ascender to baseline.\""

// typeSizes is an error when the type treatment gives no height at all for
// the film's on-screen text.
func typeSizes(d Draft) []Problem {
	lines := textLines(d)
	if len(lines) == 0 || heights(d.Breakdown.TypeTreatment.Description) > 0 {
		return nil
	}
	return []Problem{{Path: "breakdown.typeTreatment.description", Message: fmt.Sprintf(
		"gives no size for the %s of on-screen text: give "+sizeHow+".", plural(len(lines), "distinct line"))}}
}

// textKind is a kind of on-screen text the type treatment gives a size for:
// its main line, not every string of it.
type textKind struct {
	name  string
	words *regexp.Regexp // words (outside quotes) naming text of this kind
}

var textKinds = []textKind{
	{"title or headline", regexp.MustCompile(`(?i)\b(titles?|headlines?|taglines?|slogans?)\b`)},
	{"interface, chat or typed text", regexp.MustCompile(`(?i)\b(interfaces?|ui|apps?|phones?|chats?|messages?|bubbles?|notifications?|threads?|buttons?|menus?|sidebars?|dashboards?|composer|prompts?|text fields?|search (?:fields?|bars?)|input|typed)\b`)},
	{"poster or card title", regexp.MustCompile(`(?i)\b(posters?|covers?|mock-?ups?|magazines?|card (?:headlines?|titles?))\b`)},
	{"wordmark or logo text", regexp.MustCompile(`(?i)\b(wordmarks?|logos?|logotypes?|lockups?)\b`)},
}

// deviceMockup is a device drawn as a mock-up (a phone mock-up): its text
// is interface text, not a poster's.
var deviceMockup = regexp.MustCompile(`(?i)\b(phone|iphone|device|laptop|tablet|desktop|screen|browser|app)\s+mock-?ups?\b`)

// kindsNamed are the kinds of text sentence s names outside its quotes.
func kindsNamed(s string) []int {
	bare := deviceMockup.ReplaceAllString(unquoted(s), "$1")
	var out []int
	for k, tk := range textKinds {
		if tk.words.MatchString(bare) {
			out = append(out, k)
		}
	}
	return out
}

// namedLines are the lines (of at least 3 letters) sentence s names.
func namedLines(s string, lines []string) []string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSuffix(l, " (never completes)"); len([]rune(l)) >= 3 && strings.Contains(s, l) {
			out = append(out, l)
		}
	}
	return out
}

// fewTypeSizes warns when the type treatment gives no height for a kind of
// text the film shows (see textKinds): a kind is shown when a beat with
// on-screen text names it in its shot, or the type treatment names it; it
// is sized by a sentence of the type treatment with a height that names the
// kind, or, naming none, names a line the shots call that kind or carries on
// from the sentence before it. The warning names each unsized kind with a
// line of it.
func fewTypeSizes(d Draft) []Problem {
	if len(textLines(d)) == 0 {
		return nil
	}
	shown := map[int]bool{}
	example := map[int]string{} // a line the shots call each kind
	first := map[int]string{}   // else the first line of the first beat naming it
	lineKinds := map[string][]int{}
	for _, b := range d.Breakdown.Beats {
		if b.OnScreenText == nil {
			continue
		}
		lines := strings.Split(*b.OnScreenText, "; ")
		for _, s := range Sentences(b.Shot) {
			named := namedLines(s, lines)
			for _, k := range kindsNamed(s) {
				shown[k] = true
				if _, ok := first[k]; !ok {
					first[k] = strings.TrimSpace(lines[0])
				}
				for _, l := range named {
					if _, ok := example[k]; !ok {
						example[k] = l
					}
					if !slices.Contains(lineKinds[l], k) {
						lineKinds[l] = append(lineKinds[l], k)
					}
				}
			}
		}
	}
	desc := d.Breakdown.TypeTreatment.Description
	if heights(desc) == 0 {
		return nil // an error already (typeSizes)
	}
	sized := map[int]bool{}
	var prev []int
	for _, s := range Sentences(desc) {
		ks := kindsNamed(s)
		for _, k := range ks {
			shown[k] = true
		}
		if len(ks) == 0 {
			for l, lk := range lineKinds {
				if strings.Contains(s, l) {
					ks = append(ks, lk...)
				}
			}
			ks = append(ks, prev...)
		}
		if heights(s) > 0 {
			for _, k := range ks {
				sized[k] = true
			}
		}
		prev = ks
	}
	var missing []string
	for k, tk := range textKinds {
		if !shown[k] || sized[k] {
			continue
		}
		m := "the " + tk.name
		if l := cmp.Or(example[k], first[k]); l != "" {
			m += " (such as " + strconv.Quote(l) + ")"
		}
		missing = append(missing, m)
	}
	if len(missing) == 0 {
		return nil
	}
	return []Problem{{Path: "breakdown.typeTreatment.description", Message: fmt.Sprintf(
		"gives no height for %s: give "+sizeHow+". One line of each kind is enough, not every string.",
		strings.Join(missing, ", nor for "))}}
}

// kindList names the kinds of text, for the task file.
func kindList() string {
	names := make([]string, len(textKinds))
	for i, k := range textKinds {
		names[i] = k.name
	}
	return strings.Join(names, "; ")
}

// sizeVerb and shareOf are a size given by eye: "fills", "covers", "takes
// up" or "spans" with a share of the frame ("the left half", "most of the
// frame") later in the sentence, or "fills" or "covers" with a region of it
// ("the left side").
var (
	sizeVerb = regexp.MustCompile(`(?i)\b(fill(?:s|ed|ing)?|cover(?:s|ed|ing)?|takes? up|taking up|took up|span(?:s|ned|ning)?)\b`)
	shareOf  = regexp.MustCompile(`(?i)\b(half|halves|thirds?|quarters?|most of|much of)\b`)
	percent  = regexp.MustCompile(`\d\s*%`)
	// region is a part of the frame "fills" or "covers" may give by eye,
	// right after the verb: "the left side", "the frame's centre-right",
	// "most of the lower half" (not "a cover enters from the right").
	region = regexp.MustCompile(`(?i)^\s+(?:(?:most|much|all) of )?the\s+(?:[\p{L}’']+\s+){0,2}?(left|right|centre|center|central|top|bottom|upper|lower|middle|sides?|corners?)\b`)
)

// unmeasuredSizes warns on a size word with a share of the frame and no
// measured % in its sentence, once per field: sizes are measured with look.
func unmeasuredSizes(d Draft) []Problem {
	ws := []Problem{}
	for _, f := range fields(d) {
		for _, s := range Sentences(f.text) {
			bare := unquoted(s)
			v := sizeVerb.FindStringIndex(bare)
			if v == nil || percent.MatchString(s) {
				continue
			}
			share, rest := "", bare[v[1]:]
			for _, ix := range shareOf.FindAllStringIndex(rest, -1) {
				// "half a second" is a time, not a share of the frame.
				if after := strings.TrimLeft(rest[ix[1]:], " "); !strings.HasPrefix(after, "a ") && !strings.HasPrefix(after, "an ") {
					share = rest[ix[0]:ix[1]]
					break
				}
			}
			// "fills" or "covers" a region of the frame ("the left side",
			// "the frame's centre-right").
			verb := strings.ToLower(bare[v[0]:v[1]])
			if m := region.FindStringSubmatch(rest); share == "" && m != nil && (strings.HasPrefix(verb, "fill") || strings.HasPrefix(verb, "cover")) {
				share = m[1]
			}
			if share == "" {
				continue
			}
			ws = append(ws, Problem{Path: f.path, Message: fmt.Sprintf(
				"gives a size by eye (%q … %q) with no measured %%: measure it with retake-video look <film> <seconds> --crop x,y,w,h (or --grid) on a cited still and give the numbers from content (\"spans 36–64 %% of the width\"), or use a softer word with no size (\"sits in the left of the frame\").",
				bare[v[0]:v[1]], share)})
			break
		}
	}
	return ws
}
