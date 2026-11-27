package bd

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Claims is claims.md: every sentence of a draft's judgement as a numbered
// claim with the stills it cites, for the blind re-check, and the measured
// context the checker does not judge.
type Claims struct {
	Title   string
	Draft   string // the draft's path
	Opening string // the summary's measured first sentence
	Scenes  []Scene
	// Stills are every still of the film on disk: sampled, fetched with
	// frames, and look images. Paths are absolute.
	Stills []Frame
}

// Claim is one numbered claim: its place in the draft, its text word for
// word, and the full paths of the stills it cites.
type Claim struct {
	Place  string
	Text   string
	Stills []string
	// Missing are the cited times no still shows.
	Missing []float64
}

// List returns the draft's claims in the draft's order (see the comment on
// Claims).
func (c Claims) List(d Draft) []Claim {
	b := d.Breakdown
	var out []Claim
	add := func(place, text string, at []float64) {
		stills, missing := c.resolve(at)
		out = append(out, Claim{Place: place, Text: text, Stills: stills, Missing: missing})
	}
	sentences := func(place, text string, at []float64) {
		for _, s := range Sentences(text) {
			add(place, s, at)
		}
	}
	// The summary cites no frames of its own: it stands on the structure's.
	summary := strings.TrimSpace(strings.TrimPrefix(b.Summary, c.Opening))
	sentences("breakdown.summary (with the structure's stills)", summary, b.Structure.At)
	add("breakdown.structure.type", b.Structure.Type, b.Structure.At)
	sentences("breakdown.structure.note", b.Structure.Note, b.Structure.At)
	sentences("breakdown.hook.onScreen", b.Hook.OnScreen, b.Hook.At)
	sentences("breakdown.hook.whyItHolds", b.Hook.WhyItHolds, b.Hook.At)
	for i, bt := range b.Beats {
		p := fmt.Sprintf("breakdown.beats[%d]", i)
		span := fmt.Sprintf(" (%s–%s s)", secs(bt.StartSeconds), secs(bt.EndSeconds))
		add(p+".purpose"+span, bt.Purpose, bt.At)
		sentences(p+".shot"+span, bt.Shot, bt.At)
		if bt.OnScreenText == nil {
			add(p+".onScreenText"+span, "null: no main text on screen", bt.At)
			continue
		}
		for _, t := range strings.Split(*bt.OnScreenText, "; ") {
			add(p+".onScreenText"+span, `on screen: "`+t+`"`, bt.At)
		}
	}
	sentences("breakdown.typeTreatment.description", b.TypeTreatment.Description, b.TypeTreatment.At)
	sentences("breakdown.colourAndGround.description", b.ColourAndGround.Description, b.ColourAndGround.At)
	present := "false: the film ends with no held brand sign-off"
	if b.EndCard.Present {
		present = "true: the film closes on a held brand sign-off"
	}
	add("breakdown.endCard.present", present, b.EndCard.At)
	sentences("breakdown.endCard.description", b.EndCard.Description, b.EndCard.At)
	for i, x := range b.Borrow {
		sentences(fmt.Sprintf("breakdown.borrow[%d].idea", i), x.Idea, x.At)
	}
	// An act's title stands on every still the draft cites inside the act.
	cited := d.Cited()
	for i, a := range d.Acts {
		var at []float64
		for _, t := range cited {
			if t >= a.StartSeconds-0.0005 && t < a.EndSeconds-0.0005 || i == len(d.Acts)-1 && t <= a.EndSeconds+0.0005 && t >= a.StartSeconds-0.0005 {
				at = append(at, t)
			}
		}
		add(fmt.Sprintf("acts[%d].title (%s–%s s, with the stills the draft cites in it)", i, secs(a.StartSeconds), secs(a.EndSeconds)), a.Title, at)
	}
	return out
}

// resolve gives the paths of every still showing each cited time (the
// stills at the nearest still time within AtTolerance), each once, and the
// times none shows.
func (c Claims) resolve(at []float64) (stills []string, missing []float64) {
	stills = []string{}
	times := slices.Clone(at)
	sort.Float64s(times)
	for _, t := range times {
		best := math.Inf(1)
		for _, s := range c.Stills {
			if d := math.Abs(s.Seconds - t); d < best {
				best = d
			}
		}
		if best > AtTolerance+1e-9 {
			missing = append(missing, t)
			continue
		}
		for _, s := range c.Stills {
			if math.Abs(math.Abs(s.Seconds-t)-best) < 1e-6 && !slices.Contains(stills, s.Path) {
				stills = append(stills, s.Path)
			}
		}
	}
	return stills, missing
}

// Markdown renders claims.md for the draft.
func (c Claims) Markdown(d Draft) (string, []Claim) {
	claims := c.List(d)
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("# Claims to check: %s\n\n", c.Title)
	p("Written by retake-video claims from %s, word for word: one numbered claim per sentence of the draft's judgement, ", c.Draft)
	p("each with its place in the draft and the full path of every still it cites (sampled, fetched with `frames`, or from `look`). ")
	p("Give this file and the checker's brief (the task file's Blind re-check section) to the checker.\n\n")
	p("## Claims\n\n")
	for i, cl := range claims {
		p("%d. `%s`: %s\n", i+1, cl.Place, cl.Text)
		for _, s := range cl.Stills {
			p("   - %s\n", s)
		}
		for _, t := range cl.Missing {
			p("   - (no still shows %s s: fetch it with frames or look, or cite another)\n", secs(t))
		}
		if len(cl.Stills) == 0 && len(cl.Missing) == 0 {
			p("   - (cites no still)\n")
		}
	}
	p("\n## Measured, don't check\n\n")
	p("retake-video measured these; they are context for the claims above, not claims to check.\n\n")
	p("- Summary opening: %s\n\n", c.Opening)
	p("| scene | start | comes in by | from | to | confidence | evidence |\n|---|---|---|---|---|---|---|\n")
	for _, s := range c.Scenes {
		if s.Transition == nil {
			p("| %d | %s | %s | | | | |\n", s.Index, secs(s.Start), s.OpensWith)
			continue
		}
		tr := s.Transition
		p("| %d | %s | %s | %s | %s | %.2f | %s |\n", s.Index, secs(s.Start), tr.Kind, secs(tr.From), secs(tr.To), tr.Confidence, tr.Evidence)
	}
	// Camera moves are measured too: a claim taken from this table can't be
	// confirmed from stills, so the checker judges it against the table.
	var moves strings.Builder
	for _, s := range c.Scenes {
		for _, m := range s.Camera {
			fmt.Fprintf(&moves, "| %d | %s | %s | %s | %.1f |\n", s.Index, secs(m.From), secs(m.To), m.Move, m.Amount)
		}
	}
	if moves.Len() > 0 {
		p("\nCamera (measured from a fit of the whole frame; a move of only part of the frame shows smaller, or as drift):\n\n")
		p("| scene | from | to | camera | amount |\n|---|---|---|---|---|\n")
		b.WriteString(moves.String())
	}
	return b.String(), claims
}

// abbreviations end with a full stop that does not end a sentence.
var abbreviations = []string{"e.g", "i.e", "vs", "etc", "approx", "ca", "cf", "no", "fig", "mr", "mrs", "ms", "dr", "st"}

// Sentences splits text into its sentences, word for word: a sentence ends
// at a full stop, question or exclamation mark (and any closing quotes or
// brackets after it) followed by a space and a capital, a digit or an
// opening quote, unless the full stop ends a known abbreviation or a single
// letter.
func Sentences(text string) []string {
	r := []rune(strings.TrimSpace(text))
	var out []string
	start := 0
	for i := 0; i < len(r); i++ {
		if r[i] != '.' && r[i] != '!' && r[i] != '?' {
			continue
		}
		j := i + 1
		for j < len(r) && strings.ContainsRune(`"'”’)]`, r[j]) {
			j++
		}
		if j >= len(r) || !unicode.IsSpace(r[j]) {
			continue
		}
		k := j
		for k < len(r) && unicode.IsSpace(r[k]) {
			k++
		}
		if k >= len(r) || !(unicode.IsUpper(r[k]) || unicode.IsDigit(r[k]) || strings.ContainsRune(`"'“‘(`, r[k])) {
			continue
		}
		if r[i] == '.' {
			w := i
			for w > start && !unicode.IsSpace(r[w-1]) {
				w--
			}
			word := strings.ToLower(strings.TrimLeft(string(r[w:i]), `"'“‘(`))
			if slices.Contains(abbreviations, word) || len([]rune(word)) == 1 && unicode.IsLetter([]rune(word)[0]) {
				continue
			}
		}
		out = append(out, strings.TrimSpace(string(r[start:j])))
		start = k
		i = k - 1
	}
	if rest := strings.TrimSpace(string(r[start:])); rest != "" {
		out = append(out, rest)
	}
	return out
}
