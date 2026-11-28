package bd

import (
	"fmt"
	"math"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/hoangvu12/retake-video/internal/analyze"
)

// Claims is claims.md: every sentence of a draft's judgement as a numbered
// claim under the part of the draft it comes from, with the stills that
// part cites listed once, for the blind re-check, and the measured context
// the checker does not judge.
type Claims struct {
	Title   string
	Draft   string // the draft's path
	Folder  string // the film folder: still paths are listed relative to it
	Opening string // the summary's measured first sentence
	Scenes  []Scene
	// Stills are every still of the film on disk: sampled, fetched with
	// frames, and look images. Paths are absolute.
	Stills []Still
	// Sound and Palette are the measured sound and colours (nil: not
	// measured).
	Sound   *analyze.Sound
	Palette *analyze.Palette
	// Before are the claims last sent to the checker (nil: none), to tell
	// which claims are new or changed since.
	Before []ClaimKey
	// Frame is one frame's length, seconds, for the span where a
	// half-typed text goes (see endOfText).
	Frame float64
	// ChangedRun says claims --changed writes this claims.md: the checker
	// gets claims-changed.md instead, which claims.md says up top.
	ChangedRun bool
	// Covered are the draft's uncertainty entries that name on-screen text
	// (see CoveredText): the checker lists none of it as unquoted.
	Covered []string
	// Also are claims of the list last sent to bring back as changed though
	// they are not (claims --changed --also): fixed only by citing stills.
	Also []ClaimKey
}

// Still is one still of the film on disk. A look image (Look) has its crop
// in % of the frame (nil: the whole frame), says whether it carries a grid,
// the crop edges its content box ran into (Clipped), whether those were both
// across and down (Sizeless: no size stands on it, though its text still
// reads) and whether it holds no content at all (Empty), and Order ranks
// look images by when they were written (higher is later).
type Still struct {
	Seconds  float64
	Path     string
	Look     bool
	Crop     *[4]float64
	Grid     bool
	Clipped  []string
	Sizeless bool
	Empty    bool
	Order    int
	// Sum is a checksum of the still's file: a still re-extracted into
	// another picture under its name has another ("": not read).
	Sum string
}

// Claim is one numbered claim: the part of the draft it comes from
// (Heading, e.g. "breakdown.beats[2] (4.000–6.000 s)") and its field there,
// its text word for word, the times it cites and the full paths of the
// stills that show them.
type Claim struct {
	Heading string
	Field   string
	Text    string
	At      []float64
	Stills  []string
	// Missing are the cited times no still shows.
	Missing []float64
	// Refers says where the claim's stills are listed instead (an act's
	// title stands on the stills of the beats in it).
	Refers string
	// Changed is true when the claim is new or changed since the list last
	// sent to the checker (see sameAs).
	Changed bool
	// Last is where a quote marked unfinished goes (see endOfText): the
	// checker reads its final state on the still there. Long says the quote
	// is LongQuote words or more: the checker compares it word by word
	// against the look crops listed.
	Last *lastStill
	Long bool
	// sums are the sums of its stills' files, by full path (see Still.Sum).
	sums map[string]string
}

// ClaimKey is a claim as sent to the checker, to tell later whether it
// changed (see Claim.sameAs): its cited times, the stills listed for it
// (each as its folder and file name, e.g. "look/0002.000_grid.jpg") and the
// sum of each still's file, to tell a still re-extracted under its name.
type ClaimKey struct {
	Heading string            `json:"heading"`
	Field   string            `json:"field"`
	Text    string            `json:"text"`
	At      []string          `json:"at"`
	Stills  []string          `json:"stills,omitempty"`
	Sums    map[string]string `json:"sums,omitempty"`
}

// stillKey is a still's folder and file name, as a ClaimKey lists it.
func stillKey(p string) string {
	return filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p)))
}

// Key is the claim's ClaimKey.
func (c Claim) Key() ClaimKey {
	at := make([]string, len(c.At))
	for i, t := range c.At {
		at[i] = secs(t)
	}
	slices.Sort(at)
	stills := make([]string, len(c.Stills))
	var sums map[string]string
	for i, p := range c.Stills {
		stills[i] = stillKey(p)
		if sum := c.sums[p]; sum != "" {
			if sums == nil {
				sums = map[string]string{}
			}
			sums[stills[i]] = sum
		}
	}
	slices.Sort(stills)
	return ClaimKey{Heading: c.Heading, Field: c.Field, Text: c.Text, At: at, Stills: stills, Sums: sums}
}

// List returns the draft's claims in the draft's order (see the comment on
// Claims).
func (c Claims) List(d Draft) []Claim {
	b := d.Breakdown
	var out []Claim
	add := func(heading, field, text string, at []float64) {
		stills, missing := c.resolve(at)
		out = append(out, Claim{Heading: heading, Field: field, Text: text, At: at, Stills: stills, Missing: missing})
	}
	sentences := func(heading, field, text string, at []float64) {
		for _, s := range Sentences(text) {
			add(heading, field, s, at)
		}
	}
	// The summary cites no frames of its own: it stands on the structure's.
	summary := strings.TrimSpace(strings.TrimPrefix(b.Summary, c.Opening))
	sentences("breakdown.summary (with the structure's stills)", "summary", summary, b.Structure.At)
	add("breakdown.structure", "type", b.Structure.Type, b.Structure.At)
	sentences("breakdown.structure", "note", b.Structure.Note, b.Structure.At)
	sentences("breakdown.hook", "onScreen", b.Hook.OnScreen, b.Hook.At)
	sentences("breakdown.hook", "whyItHolds", b.Hook.WhyItHolds, b.Hook.At)
	for i, bt := range b.Beats {
		h := fmt.Sprintf("breakdown.beats[%d] (%s–%s s)", i, secs(bt.StartSeconds), secs(bt.EndSeconds))
		add(h, "purpose", bt.Purpose, bt.At)
		sentences(h, "shot", bt.Shot, bt.At)
		if bt.OnScreenText == nil {
			add(h, "onScreenText", "null: no main text on screen", bt.At)
			continue
		}
		for _, t := range quotes(bt) {
			add(h, "onScreenText", `on screen: "`+t+`"`, bt.At)
			cl := &out[len(out)-1]
			cl.Long = quoteWords(t) >= LongQuote
			if ls, ok := endOfText(bt, c.Scenes, c.Frame); ok && unfinished(t) {
				cl.Last = &ls
			}
		}
	}
	sentences("breakdown.typeTreatment", "description", b.TypeTreatment.Description, b.TypeTreatment.At)
	sentences("breakdown.colourAndGround", "description", b.ColourAndGround.Description, b.ColourAndGround.At)
	present := "false: the film ends with no held brand sign-off"
	if b.EndCard.Present {
		present = "true: the film closes on a held brand sign-off"
	}
	add("breakdown.endCard", "present", present, b.EndCard.At)
	sentences("breakdown.endCard", "description", b.EndCard.Description, b.EndCard.At)
	for i, x := range b.Borrow {
		sentences(fmt.Sprintf("breakdown.borrow[%d]", i), "idea", x.Idea, x.At)
	}
	// An act's title stands on the stills of the beats in it, listed above.
	for i, a := range d.Acts {
		var in []int
		for k, bt := range b.Beats {
			if bt.StartSeconds < a.EndSeconds-0.0005 && bt.EndSeconds > a.StartSeconds+0.0005 {
				in = append(in, k)
			}
		}
		cl := Claim{Heading: fmt.Sprintf("acts[%d] (%s–%s s)", i, secs(a.StartSeconds), secs(a.EndSeconds)), Field: "title", Text: a.Title, Stills: []string{}}
		switch {
		case len(in) == 1:
			cl.Refers = fmt.Sprintf("the stills listed above under breakdown.beats[%d], the beat in this act", in[0])
		case len(in) > 1:
			cl.Refers = fmt.Sprintf("the stills listed above under breakdown.beats[%d] to breakdown.beats[%d], the beats in this act", in[0], in[len(in)-1])
		default:
			cl.Refers = "no beat lies in this act"
		}
		for _, k := range in {
			for _, t := range b.Beats[k].At {
				if !slices.Contains(cl.At, t) {
					cl.At = append(cl.At, t)
				}
			}
		}
		// Listed in claims-changed.md, where the beats may not be.
		cl.Stills, cl.Missing = c.resolve(cl.At)
		out = append(out, cl)
	}
	c.markChanged(out)
	return out
}

// markChanged marks the claims new or changed since the list last sent
// (Before): see sameAs.
func (c Claims) markChanged(out []Claim) {
	for i := range out {
		if out[i].sums == nil {
			out[i].sums = map[string]string{}
			for _, p := range out[i].Stills {
				if k := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == p }); k >= 0 {
					out[i].sums[p] = c.Stills[k].Sum
				}
			}
		}
		out[i].Changed = !slices.ContainsFunc(c.Before, out[i].sameAs)
	}
	// Each claim named with Also comes back: the claim under the same heading
	// with its words, else one in the same section (its beat retimed).
	for _, k := range c.Also {
		same := func(cl Claim) bool { return cl.Text == k.Text && cl.Field == k.Field && cl.Heading == k.Heading }
		i := slices.IndexFunc(out, same)
		if i < 0 {
			i = slices.IndexFunc(out, func(cl Claim) bool {
				return cl.Text == k.Text && cl.Field == k.Field && section(cl.Heading) == section(k.Heading)
			})
		}
		if i >= 0 {
			out[i].Changed = true
		}
	}
}

// section is the part of the draft a heading names, without its index or
// times ("breakdown.beats[2] (4.000–6.000 s)" is "breakdown.beats"): a claim
// keeps its section when beats are added or retimed around it.
func section(heading string) string {
	h, _, _ := strings.Cut(heading, " ")
	if i := strings.Index(h, "["); i >= 0 {
		h = h[:i]
	}
	return h
}

// sameAs says whether the claim is one sent before (k) unchanged: the same
// words in the same field and section, still citing every time and still k
// did, none of those stills re-extracted into another picture (its sum
// differs). A time added to its field (to at, or a still of a new time or a
// new look image) changes it only when the claim names that time: the still
// was added for it. (A list written before stills were kept compares times
// only.)
func (c Claim) sameAs(k ClaimKey) bool {
	if k.Text != c.Text || k.Field != c.Field || section(k.Heading) != section(c.Heading) {
		return false
	}
	now := c.Key()
	var added []float64
	for _, a := range k.At {
		if !slices.Contains(now.At, a) {
			return false
		}
	}
	for _, a := range now.At {
		if !slices.Contains(k.At, a) {
			if v, err := strconv.ParseFloat(a, 64); err == nil {
				added = append(added, v)
			}
		}
	}
	if k.Stills != nil {
		for _, s := range k.Stills {
			if !slices.Contains(now.Stills, s) || k.Sums[s] != "" && now.Sums[s] != "" && k.Sums[s] != now.Sums[s] {
				return false
			}
		}
		for _, s := range now.Stills {
			if !slices.Contains(k.Stills, s) {
				name := path.Base(s)
				if v, err := strconv.ParseFloat(name[:min(8, len(name))], 64); err == nil {
					added = append(added, v)
				}
			}
		}
	}
	return !namesAny(c.Text, added)
}

// namesAny says whether text names one of the times (see namedTimes).
func namesAny(text string, times []float64) bool {
	return slices.ContainsFunc(namedTimes(text, times), func(v float64) bool {
		return slices.ContainsFunc(times, func(t float64) bool { return math.Abs(t-v) <= AtTolerance+1e-9 })
	})
}

// resolve gives, for each cited time, the paths of the stills of it still
// in use (see inUse), each once, and the times no still shows (none within
// AtTolerance).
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
		var of []Still
		for _, s := range c.Stills {
			if math.Abs(math.Abs(s.Seconds-t)-best) < 1e-6 {
				of = append(of, s)
			}
		}
		// A time only crops show gets the full frame too: the still nearest
		// it within AtTolerance, else a full-frame look (claims writes one).
		if !slices.ContainsFunc(of, fullFrame) {
			if s, ok := c.nearestFull(t); ok {
				of = append(of, s)
			}
		}
		for _, p := range inUse(of) {
			if !slices.Contains(stills, p) {
				stills = append(stills, p)
			}
		}
	}
	return stills, missing
}

// fullFrame says a still shows the whole frame plainly: sampled, fetched
// with frames, or a look with no crop and no grid.
func fullFrame(s Still) bool { return !s.Look || s.Crop == nil && !s.Grid }

// nearestFull is the still showing the whole frame plainly nearest t, within
// AtTolerance: a sampled or fetched one before a look.
func (c Claims) nearestFull(t float64) (Still, bool) {
	var out Still
	best := math.Inf(1)
	for _, s := range c.Stills {
		d := math.Abs(s.Seconds - t)
		if s.Look {
			d += AtTolerance // a look counts only when no still is as near
		}
		if fullFrame(s) && math.Abs(s.Seconds-t) <= AtTolerance+1e-9 && d < best {
			out, best = s, d
		}
	}
	return out, !math.IsInf(best, 1)
}

// CropOnly are the times of look crops (or grids) no still showing the whole
// frame plainly lies within AtTolerance of: claims writes the full frame
// there, so a claim citing one gets a full still.
func CropOnly(stills []Still) []float64 {
	var out []float64
	for _, s := range stills {
		if !s.Look || fullFrame(s) || slices.ContainsFunc(out, func(t float64) bool { return math.Abs(t-s.Seconds) < 0.0005 }) {
			continue
		}
		if !slices.ContainsFunc(stills, func(o Still) bool { return fullFrame(o) && math.Abs(o.Seconds-s.Seconds) <= AtTolerance+1e-9 }) {
			out = append(out, s.Seconds)
		}
	}
	return out
}

// SameCrop is how much two look crops of one frame must overlap (the share
// of their union they have in common) for the later to replace the earlier:
// a crop taken again, a little tighter or wider, of the same place.
const SameCrop = 0.5

// inUse picks the stills of one frame a claim needs: its still (sampled or
// fetched with frames) and the look images still in use, latest first among
// the looks: the latest crop of each place (a crop overlapping a later one
// by SameCrop or more was abandoned for it; a crop clipped both across and
// down still shows its text, so it is listed, but abandons no crop a size
// stands on), the latest grid of each place (the whole frame for a grid with
// no crop), and the plain full frame only when no still shows the frame.
// When every look of a frame no still shows was dropped, the latest stays,
// so the frame keeps an image.
func inUse(of []Still) []string {
	var base []string
	var looks []Still
	for _, s := range of {
		switch {
		case s.Look:
			looks = append(looks, s)
		case !slices.Contains(base, s.Path):
			base = append(base, s.Path)
		}
	}
	sort.SliceStable(looks, func(i, j int) bool { return looks[i].Order > looks[j].Order })
	var kept []Still
	// place is a look's crop, the whole frame when it has none.
	place := func(s Still) [4]float64 {
		if s.Crop == nil {
			return [4]float64{0, 0, 100, 100}
		}
		return *s.Crop
	}
	for _, s := range looks {
		switch {
		case s.Grid:
			// A grid measures positions, so a clipped content box drops none;
			// a later grid of the same place replaces it.
			if !slices.ContainsFunc(kept, func(k Still) bool { return k.Grid && overlap(place(k), place(s)) >= SameCrop }) {
				kept = append(kept, s)
			}
		case s.Crop == nil:
			if len(base) == 0 && !slices.ContainsFunc(kept, func(k Still) bool { return k.Crop == nil && !k.Grid }) {
				kept = append(kept, s)
			}
		case !slices.ContainsFunc(kept, func(k Still) bool {
			return k.Crop != nil && !k.Grid && (s.Sizeless || !k.Sizeless) && overlap(*k.Crop, *s.Crop) >= SameCrop
		}):
			kept = append(kept, s)
		}
	}
	if len(base) == 0 && len(kept) == 0 && len(looks) > 0 {
		kept = looks[:1]
	}
	// The looks in the order they were written.
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].Order < kept[j].Order })
	for _, k := range kept {
		base = append(base, k.Path)
	}
	return base
}

// overlap is the share of the union of two crops (x, y, w, h) they have in
// common.
func overlap(a, b [4]float64) float64 {
	w := min(a[0]+a[2], b[0]+b[2]) - max(a[0], b[0])
	h := min(a[1]+a[3], b[1]+b[3]) - max(a[1], b[1])
	if w <= 0 || h <= 0 {
		return 0
	}
	in := w * h
	return in / (a[2]*a[3] + b[2]*b[3] - in)
}

// Markdown renders claims.md for the draft, and the claims in it.
func (c Claims) Markdown(d Draft) (string, []Claim) {
	claims := c.List(d)
	return c.render(claims, false), claims
}

// textEntry says an uncertainty entry is about on-screen text: it quotes
// some, or names text, words or lines left unread.
var textEntry = regexp.MustCompile(`(?i)(?:^|[\s(])['‘“"]\S|\b(texts?|words?|lines?|labels?|paragraphs?|captions?|letters?|copy|illegible|legible|blurred|unreadable|cut off|truncated|small type|quoted)\b`)

// CoveredText are the uncertainty entries of the draft that name on-screen
// text: what the draft says it could not read or quote, which the checker
// does not list as unquoted.
func CoveredText(d Draft) []string {
	var out []string
	for _, u := range d.Breakdown.Uncertainty {
		if u = strings.TrimSpace(u); u != "" && textEntry.MatchString(u) {
			out = append(out, u)
		}
	}
	return out
}

// ChangedMarkdown renders the claims that are new or changed since the list
// last sent to the checker (see Claims.Before), numbered as in claims.md,
// each heading with every still its claims need.
func (c Claims) ChangedMarkdown(claims []Claim) string { return c.render(claims, true) }

// clipMark marks a look still whose content box ran into its crop's edges:
// the sizes it can't give, its text still readable.
func (c Claims) clipMark(path string) string {
	i := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == path })
	if i < 0 || !c.Stills[i].Look || len(c.Stills[i].Clipped) == 0 {
		return ""
	}
	e := c.Stills[i].Clipped
	across := slices.Contains(e, "left") || slices.Contains(e, "right")
	down := slices.Contains(e, "top") || slices.Contains(e, "bottom")
	lost := "height doesn't"
	switch {
	case across && down:
		lost = "width and height don't"
	case across:
		lost = "width doesn't"
	}
	return fmt.Sprintf(" (clipped at the %s: its content's %s stand; its text still reads)", strings.Join(e, ", "), lost)
}

// changeMark marks a still inside a scene change other than a cut (a
// dissolve, crossfade, fade or move), from its start to where the new
// picture has settled: text there fades or moves, and the checker lists it
// as unquoted only when it reads plainly.
func (c Claims) changeMark(path string) string {
	i := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == path })
	if i < 0 {
		return ""
	}
	t := c.Stills[i].Seconds
	for _, sc := range c.Scenes {
		if tr := sc.Transition; tr != nil && tr.Kind != "cut" && t >= tr.From-0.0005 && t < tr.To-0.0005 {
			return fmt.Sprintf(" (inside the %s from %s to %s s)", tr.Kind, secs(tr.From), secs(tr.To))
		}
	}
	return ""
}

// beatStart is a beat heading's start ("breakdown.beats[2] (4.000–6.000
// s)").
var beatStart = regexp.MustCompile(`^breakdown\.beats\[\d+\] \((\d+\.\d+)–`)

// beforeMark marks a still a beat cites from before its start (the picture
// before an onset, to date it): its text belongs to the beat before, and
// the checker lists none of it as unquoted here.
func (c Claims) beforeMark(path, heading string) string {
	m := beatStart.FindStringSubmatch(heading)
	i := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == path })
	if m == nil || i < 0 {
		return ""
	}
	if start, err := strconv.ParseFloat(m[1], 64); err != nil || c.Stills[i].Seconds >= start-AtTolerance-1e-9 {
		return ""
	}
	return " (before this beat, for dating)"
}

// backsMark marks the full frame claims wrote for a time only look crops
// were cited at (see CropOnly): the crops among the listed stills (with) it
// backs, so the checker counts it as cited by them.
func (c Claims) backsMark(path string, with []string) string {
	i := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == path })
	if i < 0 || !c.Stills[i].Look || !fullFrame(c.Stills[i]) {
		return ""
	}
	t := c.Stills[i].Seconds
	near := func(s Still) bool { return math.Abs(s.Seconds-t) <= AtTolerance+1e-9 }
	if slices.ContainsFunc(c.Stills, func(s Still) bool { return !s.Look && near(s) }) {
		return ""
	}
	var crops []string
	for _, p := range with {
		k := slices.IndexFunc(c.Stills, func(s Still) bool { return s.Path == p })
		if k >= 0 && c.Stills[k].Look && !fullFrame(c.Stills[k]) && near(c.Stills[k]) {
			crops = append(crops, c.rel(p))
		}
	}
	if len(crops) == 0 {
		return ""
	}
	return fmt.Sprintf(" (full frame for crop %s)", strings.Join(crops, ", "))
}

// textCrops are the look crops (no grid) of the times at that hold content,
// newest first, each relative to the film folder.
func (c Claims) textCrops(at []float64) []string {
	var crops []Still
	for _, s := range c.Stills {
		if s.Look && s.Crop != nil && !s.Grid && !s.Empty &&
			slices.ContainsFunc(at, func(t float64) bool { return math.Abs(s.Seconds-t) <= AtTolerance+1e-9 }) {
			crops = append(crops, s)
		}
	}
	sort.SliceStable(crops, func(i, j int) bool { return crops[i].Order > crops[j].Order })
	out := make([]string, len(crops))
	for i, s := range crops {
		out[i] = c.rel(s.Path)
	}
	return out
}

// rel is a still's path relative to the film folder, when it lies in it.
func (c Claims) rel(path string) string {
	if c.Folder == "" {
		return path
	}
	r, err := filepath.Rel(c.Folder, path)
	if err != nil || strings.HasPrefix(r, "..") {
		return path
	}
	return r
}

func (c Claims) render(claims []Claim, changedOnly bool) string {
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("# Claims to check: %s\n\n", c.Title)
	if c.ChangedRun && !changedOnly {
		p("**Not for the checker this round:** claims --changed wrote this full list for reference; give the checker %s, not this file.\n\n", ChangedFile)
	}
	if changedOnly {
		p("Written by retake-video claims --changed from %s: only the claims new or changed since the list last sent to the checker (reworded, a still they were checked on lost or re-extracted, or a still added at a time they name), numbered as in %s. ", c.Draft, ClaimsFile)
	} else {
		p("Written by retake-video claims from %s, word for word: one numbered claim per sentence of the draft's judgement. ", c.Draft)
	}
	p("Each heading is the part of the draft its claims come from, with every still that part cites listed once under it: ")
	p("for each cited second, its still (sampled or fetched with `frames`) and the `look` images of it still in use. ")
	p("Under a claim that names times, the stills of each time are listed again (\"at 0.250 s: …\"), first those at a and at b of a \"between a and b s\": the checker says what each end shows. ")
	p("Under a quote marked unfinished, the stills where its text goes are listed (the last of its scene at a cut, every still through a dissolve or fade): the checker judges the quote against the fullest state they show, its final state. ")
	p("A look crop marked clipped gives no size its clip cuts off, but its text still reads. ")
	p("A still marked \"full frame for crop …\" is the whole frame of a time the draft cites only by that crop: it counts as cited by the crop. ")
	p("Under a long quote, the checker compares it word by word against the look crops listed (newest first) and gives every word missing, added or different. ")
	p("A still marked \"inside the <change> from a to b s\" lies in a dissolve, crossfade or other scene change, where pictures blend or move: in a beat's `unquoted:` answer, text from it counts only when it reads plainly and the beat doesn't already quote it. ")
	p("A still marked \"before this beat, for dating\" shows the picture before the beat starts, cited to date an onset: in the beat's `unquoted:` answer, list no text from it. ")
	if changedOnly {
		p("Under each beat, the text it already quotes is given as context (\"Already quoted in this beat, don't check\"); after the beat's last claim here, and only there, the checker also answers `unquoted:` with the legible text the beat's stills show that neither its on-screen claims here nor that context gives. ")
	} else {
		p("After each beat's last on-screen text, and only there, the checker also answers `unquoted:` with the legible text the beat's stills show that none of its quotes gives. ")
	}
	p("Give this file and the checker's brief (the task file's Blind re-check section) to the checker.\n\n")
	if c.Folder != "" {
		p("Still paths are relative to the film folder `%s`: open `%s` for `%s`.\n\n", c.Folder,
			filepath.Join(c.Folder, "sampled", "0001.000.jpg"), filepath.Join("sampled", "0001.000.jpg"))
	}
	covered := ""
	if len(c.Covered) > 0 {
		covered = " nor any entry under Covered names"
		p("## Covered by the uncertainty section, don't list as unquoted\n\n")
		p("The draft says it could not read or quote this text (small, blurred or cut off): in an `unquoted:` answer, leave out any text these entries name. They are not claims: don't answer them.\n\n")
		for _, u := range c.Covered {
			p("- %s\n", u)
		}
		p("\n")
	}
	p("## Claims\n\n")
	var last []string
	head := ""
	for i, cl := range claims {
		if changedOnly && !cl.Changed {
			continue
		}
		if cl.Heading != head {
			head = cl.Heading
			p("### %s\n\n", head)
			switch {
			case cl.Refers != "" && !changedOnly:
				p("- (%s)\n", cl.Refers)
				last = nil
			case len(cl.Stills) > 0 && slices.Equal(cl.Stills, last) && len(cl.Missing) == 0:
				p("- (the same stills as above)\n")
			default:
				for _, s := range cl.Stills {
					p("- %s%s%s%s%s\n", c.rel(s), c.clipMark(s), c.backsMark(s, cl.Stills), c.changeMark(s), c.beforeMark(s, head))
				}
				for _, t := range cl.Missing {
					p("- (no still shows %s s: fetch it with frames or look, or cite another)\n", secs(t))
				}
				if len(cl.Stills) == 0 && len(cl.Missing) == 0 {
					p("- (cites no still)\n")
				}
				last = cl.Stills
			}
			// On a --changed round, a beat's text the checker does not get
			// as claims is context: it is quoted already.
			if changedOnly && section(head) == "breakdown.beats" {
				p("- Already quoted in this beat, don't check: %s\n", quotedContext(claims, head))
			}
			p("\n")
		}
		p("%d. `%s`: %s\n", i+1, cl.Field, cl.Text)
		// The stills of every time the claim names: both ends of a "between a
		// and b", for the checker to say what each shows, then the others.
		for _, t := range namedTimes(cl.Text, cl.At) {
			stills, missing := c.resolve([]float64{t})
			if len(missing) > 0 {
				p("   - at %s s: (no still shows it: fetch it with frames or look, or cite another)\n", secs(t))
				continue
			}
			rel := make([]string, len(stills))
			for k, s := range stills {
				rel[k] = c.rel(s)
			}
			p("   - at %s s: %s\n", secs(t), strings.Join(rel, ", "))
		}
		// A quote marked unfinished: the still where its text goes, for its
		// final state.
		if ls := cl.Last; ls != nil && ls.through != "" {
			// Through a dissolve or fade: every still of the span, for the
			// last where the text still reads.
			var rel []string
			for _, s := range c.Stills {
				if ls.in(s.Seconds) && fullFrame(s) && !slices.Contains(rel, c.rel(s.Path)) {
					rel = append(rel, c.rel(s.Path))
				}
			}
			slices.SortFunc(rel, func(a, b string) int { return strings.Compare(filepath.Base(a), filepath.Base(b)) })
			if len(rel) > 0 {
				p("   - unfinished: the stills through the %s from %s to %s s, where the text goes: %s (say what each shows; the quote must be the fullest state they show, from the last where the text still reads)\n",
					ls.through, secs(ls.from), secs(ls.last), strings.Join(rel, ", "))
			} else {
				p("   - unfinished: no still shows the %s from %s to %s s, where the text goes (fetch them with frames --from %s --to %s, or say the quote is unchecked)\n",
					ls.through, secs(ls.from), secs(ls.last), secs(ls.from), secs(ls.last))
			}
		} else if ls != nil {
			if stills, missing := c.resolve([]float64{ls.last}); len(missing) == 0 {
				rel := make([]string, len(stills))
				for k, s := range stills {
					rel[k] = c.rel(s)
				}
				p("   - unfinished: the last still before the text goes, at %s s: %s (say what it shows: the quote is its final state)\n", secs(ls.last), strings.Join(rel, ", "))
			} else {
				p("   - unfinished: no still shows %s s, the last before the text goes (fetch it with frames --from %s --to %s, or say the quote is unchecked)\n", secs(ls.last), secs(ls.from), secs(ls.last))
			}
		}
		// A long quote: compared word by word against the look crops.
		if cl.Long {
			crops := c.textCrops(cl.At)
			if len(crops) > 0 {
				p("   - long quote: compare it word by word against the look crops (newest first) %s, and give every word missing, added or different\n", strings.Join(crops, ", "))
			} else {
				p("   - long quote: no look crop is listed; compare it word by word against the stills above, and give every word missing, added or different\n")
			}
		}
		// After a beat's last on-screen text, the ask for legible text its
		// stills show that no quote of the beat gives.
		switch {
		case changedOnly:
			// After a beat's last changed claim, the ask against the
			// beat's whole text: the changed quotes and the context.
			if section(head) == "breakdown.beats" && !slices.ContainsFunc(claims[i+1:], func(n Claim) bool { return n.Changed && n.Heading == head }) {
				p("   - (also answer `%d: unquoted: …` with every legible text these stills show that neither the on-screen claims above nor the text already quoted in this beat gives%s, or `%d: unquoted: none`)\n", i+1, covered, i+1)
			}
		case cl.Field == "onScreenText" && strings.HasPrefix(cl.Text, "on screen: ") &&
			(i+1 >= len(claims) || claims[i+1].Heading != cl.Heading || claims[i+1].Field != "onScreenText"):
			p("   - (also answer `%d: unquoted: …` with every legible text these stills show that no on-screen claim of this beat quotes%s, or `%d: unquoted: none`)\n", i+1, covered, i+1)
		}
		if i+1 < len(claims) && claims[i+1].Heading != head {
			p("\n")
		}
	}
	p("\n## Measured, don't check\n\n")
	p("retake-video measured these; they are context for the claims above, not claims to check. A claim that states one of them is judged against it.\n\n")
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
			fmt.Fprintf(&moves, "| %d | %s | %s | %s | %s | %s |\n", s.Index, secs(m.From), secs(m.To), m.Move, m.Size(), m.Note)
		}
	}
	if moves.Len() > 0 {
		p("\nCamera (a pan, tilt, push or pull only when the whole frame moves; `layer` when part holds still while the rest moves; `unclear` when fades or new graphics drive the change; a push or pull's amount is its factor, 2.20× growing, 0.75× shrinking):\n\n")
		p("| scene | from | to | camera | amount | note |\n|---|---|---|---|---|---|\n")
		b.WriteString(moves.String())
	}
	b.WriteString(soundLines(c.Sound))
	b.WriteString(paletteLines(c.Palette))
	return b.String()
}

// quotedContext is the on-screen text of the beat under heading that is not
// a changed claim, the quotes joined with "; ": the text the checker
// confirmed before.
func quotedContext(claims []Claim, heading string) string {
	var qs []string
	null := false
	for _, cl := range claims {
		if cl.Heading != heading || cl.Field != "onScreenText" || cl.Changed {
			continue
		}
		if t, ok := strings.CutPrefix(cl.Text, "on screen: "); ok {
			qs = append(qs, t)
		} else {
			null = true
		}
	}
	switch {
	case len(qs) > 0:
		return strings.Join(qs, "; ")
	case null:
		return "none (the beat claims no main text on screen)"
	}
	return "none besides the on-screen claims below"
}

// betweenAnd is "between a and b" (s optional after each).
var betweenAnd = regexp.MustCompile(`(?i)\bbetween\s+(\d+(?:\.\d+)?)\s*s?\s+and\s+(\d+(?:\.\d+)?)`)

// betweenEnds are the times a and b of each "between a and b" in text, in
// order, each once.
func betweenEnds(text string) []float64 {
	var out []float64
	for _, m := range betweenAnd.FindAllStringSubmatch(unquoted(text), -1) {
		for _, n := range m[1:] {
			if v, err := strconv.ParseFloat(n, 64); err == nil && !slices.ContainsFunc(out, func(x float64) bool { return math.Abs(x-v) < 0.0005 }) {
				out = append(out, v)
			}
		}
	}
	return out
}

// namedTime is a time written in a claim: a number with decimals, or a whole
// number of seconds ("0 s"), not a share or a factor ("12.5 %", "2.2×").
var namedTime = regexp.MustCompile(`(\d+(?:\.\d+)?)(\s*s\b)?(\s*[%×])?`)

// namedTimes are the times a claim's text names, each once: the ends of each
// "between a and b" first (named or cited, the checker says what each shows),
// then every other time it names that at cites, however its decimals are
// written ("0.25" names the still at 0.250).
func namedTimes(text string, at []float64) []float64 {
	out := betweenEnds(text)
	for _, m := range namedTime.FindAllStringSubmatch(unquoted(text), -1) {
		if m[3] != "" || !strings.Contains(m[1], ".") && m[2] == "" {
			continue
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil || !slices.ContainsFunc(at, func(t float64) bool { return math.Abs(t-v) <= AtTolerance+1e-9 }) ||
			slices.ContainsFunc(out, func(x float64) bool { return math.Abs(x-v) <= AtTolerance+1e-9 }) {
			continue
		}
		out = append(out, v)
	}
	return out
}

// soundLines is the measured sound for the measured block.
func soundLines(s *analyze.Sound) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	p := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }
	p("\nSound (measured from the mix):\n\n")
	if s.Note != "" {
		p("- %s\n", s.Note)
	}
	if !s.HasAudio {
		return b.String()
	}
	if s.IntegratedLoudnessLUFS != nil {
		p("- Loudness: %.1f LUFS integrated", *s.IntegratedLoudnessLUFS)
		if s.TruePeakDBTP != nil {
			p(", true peak %.1f dBTP", *s.TruePeakDBTP)
		}
		p("\n")
	}
	hits := make([]string, len(s.Hits))
	for i, h := range s.Hits {
		hits[i] = secs(h.Seconds) + " s"
	}
	if len(hits) == 0 {
		p("- Hits: none\n")
	} else {
		p("- Hits (the %d strongest of %d detected): %s\n", len(hits), s.HitsDetected, strings.Join(hits, ", "))
	}
	sil := make([]string, len(s.Silences))
	for i, x := range s.Silences {
		sil[i] = secs(x.From) + "–" + secs(x.To) + " s"
	}
	if len(sil) == 0 {
		p("- Silences: none\n")
	} else {
		p("- Silences (below %.0f dBFS): %s\n", s.SilenceFloorDBFS, strings.Join(sil, ", "))
	}
	if s.Tempo.BPM != nil {
		p("- Tempo: %.1f BPM (confidence %.2f)\n", *s.Tempo.BPM, s.Tempo.Confidence)
	} else {
		p("- Tempo: no steady beat (confidence %.2f)\n", s.Tempo.Confidence)
	}
	// Each by its time, so a sentence naming one is judged against it.
	on := make([]string, len(s.SceneChangesOnHits.Changes))
	for i, c := range s.SceneChangesOnHits.Changes {
		on[i] = fmt.Sprintf("%s s (hit at %s s)", secs(c.Seconds), secs(c.HitSeconds))
	}
	p("- Scene changes on a hit: %d of %d", s.SceneChangesOnHits.Count, s.SceneChangesOnHits.SceneChanges)
	if len(on) > 0 {
		p(": %s", strings.Join(on, ", "))
	}
	p("\n")
	return b.String()
}

// paletteLines is the measured palette for the measured block.
func paletteLines(pl *analyze.Palette) string {
	if pl == nil || len(pl.Colours) == 0 {
		return ""
	}
	list := func(cs []analyze.Colour) string {
		out := make([]string, len(cs))
		for i, c := range cs {
			out[i] = fmt.Sprintf("%s %.0f %%", c.Hex, c.Share*100)
		}
		return strings.Join(out, ", ")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nPalette (measured; share of the picture over the running time; the overall ground and mood, never one element):\n\n- Film: %s\n", list(pl.Colours))
	for _, s := range pl.Scenes {
		fmt.Fprintf(&b, "- Scene %d: %s\n", s.Index, list(s.Colours))
	}
	return b.String()
}

// abbreviations end with a full stop that does not end a sentence.
var abbreviations = []string{"e.g", "i.e", "vs", "etc", "approx", "ca", "cf", "no", "fig", "mr", "mrs", "ms", "dr", "st"}

// Sentences splits text into its sentences, word for word: a sentence ends
// at a full stop, question or exclamation mark (and any closing quotes or
// brackets after it) followed by a space and a capital, a digit or an
// opening quote, unless the full stop ends a known abbreviation or a single
// letter (an initial). A single letter after a number is a unit ("2.25 s."):
// its full stop ends the sentence. A full stop inside a quote ('family.',
// "Get access. Now.") ends none: a quote ending a sentence joins the next.
func Sentences(text string) []string {
	r := []rune(strings.TrimSpace(text))
	in := quoted(r)
	var out []string
	start := 0
	for i := 0; i < len(r); i++ {
		if r[i] != '.' && r[i] != '!' && r[i] != '?' || in[i] {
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
			initial := len([]rune(word)) == 1 && unicode.IsLetter([]rune(word)[0]) && !afterNumber(r[start:w])
			if slices.Contains(abbreviations, word) || initial {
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

// afterNumber says whether the text before a word ends with a number (then
// spaces): the word is its unit.
func afterNumber(before []rune) bool {
	k := len(before)
	for k > 0 && unicode.IsSpace(before[k-1]) {
		k--
	}
	return k < len(before) && k > 0 && unicode.IsDigit(before[k-1])
}

// quoted marks the runes of text inside quotes, the quote marks included: a
// span from an opening quote (", “, ‘, or ' at the start of a word) to its
// closing quote at the end of a word. An apostrophe inside a word ("film's",
// 'Let's goo!') opens or closes nothing, and a quote never closed marks
// nothing.
func quoted(r []rune) []bool {
	in := make([]bool, len(r))
	for i := 0; i < len(r); i++ {
		var closers string
		switch r[i] {
		case '"':
			closers = `"”`
		case '“':
			closers = `”"`
		case '‘', '\'':
			closers = `’'`
		default:
			continue
		}
		if (r[i] == '"' || r[i] == '\'') && i > 0 && !unicode.IsSpace(r[i-1]) && !strings.ContainsRune(`([{/—–-`, r[i-1]) {
			continue // inside or at the end of a word
		}
		if i+1 >= len(r) || unicode.IsSpace(r[i+1]) {
			continue
		}
		end := -1
		for j := i + 2; j < len(r); j++ {
			if strings.ContainsRune(closers, r[j]) && !unicode.IsSpace(r[j-1]) &&
				(j+1 >= len(r) || !(unicode.IsLetter(r[j+1]) || unicode.IsDigit(r[j+1]))) {
				end = j
				break
			}
		}
		if end < 0 {
			continue
		}
		for k := i; k <= end; k++ {
			in[k] = true
		}
		i = end
	}
	return in
}

// unquoted is s with what it quotes left out (each quote becomes a space).
func unquoted(s string) string {
	r := []rune(s)
	in := quoted(r)
	var b strings.Builder
	for i, c := range r {
		switch {
		case !in[i]:
			b.WriteRune(c)
		case i == 0 || !in[i-1]:
			b.WriteRune(' ')
		}
	}
	return b.String()
}
