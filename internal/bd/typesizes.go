package bd

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TypeSizes is the most sizes the type treatment is asked for: one per
// distinct line of on-screen text, up to this many.
const TypeSizes = 8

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

const sizeHow = "the height of each line of main text as a %% of the frame's height, measured with look --crop around that one line on a cited still (content.lines[].h: cap height on capitals, \"ascender to baseline\" on mixed case, descenders left out), " +
	"e.g. \"BIG IRON, cap height 3.1 %%\"; lines that share a style may share a size when the description says so (\"all four title cards 5.4 %%\")"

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

// fewTypeSizes warns when the type treatment gives fewer heights than the
// film has distinct lines of on-screen text, up to TypeSizes, naming lines
// it doesn't mention.
func fewTypeSizes(d Draft) []Problem {
	lines := textLines(d)
	desc := d.Breakdown.TypeTreatment.Description
	got, need := heights(desc), min(len(lines), TypeSizes)
	if got == 0 || got >= need {
		return nil
	}
	var unnamed []string
	for _, l := range lines {
		if !strings.Contains(strings.ToLower(desc), strings.ToLower(strings.TrimSuffix(l, " (never completes)"))) {
			unnamed = append(unnamed, strconv.Quote(l))
		}
		if len(unnamed) == 4 {
			break
		}
	}
	msg := fmt.Sprintf("gives %s for %s of on-screen text: give "+sizeHow+", for up to %d lines.",
		plural(got, "height"), plural(len(lines), "distinct line"), TypeSizes)
	if len(unnamed) > 0 {
		msg += " Not named here: " + strings.Join(unnamed, ", ") + "."
	}
	return []Problem{{Path: "breakdown.typeTreatment.description", Message: msg}}
}
