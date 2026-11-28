package bd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Problem is one thing wrong with a draft, at a place an agent can find:
// a path into the draft such as "breakdown.beats[2].at[1]".
type Problem struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (p Problem) String() string { return p.Path + ": " + p.Message }

// Rules are the measured facts a draft is checked against.
type Rules struct {
	Duration float64   // the film's length, seconds (3 decimals)
	Opening  string    // the summary's measured first sentence
	Frames   []float64 // every citable frame time: sampled and requested
	Scenes   int       // the measured scene count
	// EndCard is the film's end-card candidate (nil: none), for the end
	// card check (see endCandidate).
	EndCard *EndCandidate
	// SceneChanges are the measured scenes after the first, each with how
	// it comes in, for the uncertain transition warning.
	SceneChanges []Scene
	// TitleCards are the starts of the measured title cards: with two or
	// more, an act starts at each one (see titleCardActs).
	TitleCards []float64
	// Changing are the changing stretches, for the early quote warning.
	Changing []Changing
	// Frame is one frame's length, seconds: a state within a frame of its
	// scene's start begins with the scene (see onsetChecks).
	Frame float64
	// Sampled are the sampled frames' times (nil: take Frames), for the
	// still a beat may cite before its start (see beforeStart).
	Sampled []float64
	// Arrivals are the measured arrivals of text or marks, for the uncited
	// arrival and coarse hook warnings.
	Arrivals []Arrival
	// Crops are the times of the film's look crops: text called illegible
	// on one may stay unquoted (see parkedText).
	Crops []float64
	// Film is the film as commands take it, for the commands a message
	// names ("" writes <film>).
	Film string
}

// filmArg is the film in a command a message names.
func (r Rules) filmArg() string {
	if r.Film == "" {
		return "<film>"
	}
	return quote(r.Film)
}

// BeatsPerScene is how many beats per measured scene a draft may have before
// validate warns that its beats are finer than scene-level units of purpose.
const BeatsPerScene = 2.5

// Warnings are what is likely wrong with a draft without failing it.
func Warnings(d Draft, r Rules) []Problem {
	ws := []Problem{}
	if n := len(d.Breakdown.Beats); r.Scenes > 0 && float64(n) > BeatsPerScene*float64(r.Scenes) {
		ws = append(ws, Problem{Path: "breakdown.beats", Message: fmt.Sprintf(
			"%d beats for %d scenes is more than %g per scene: a beat is a scene-level unit of purpose, usually 1 to 3 per scene. "+
				"Merge neighbouring beats that serve the same purpose and describe their sub-moments in the merged beat's shot.",
			n, r.Scenes, BeatsPerScene)})
	}
	ws = append(ws, fewTypeSizes(d)...)
	ws = append(ws, uncertainKinds(d, r.SceneChanges)...)
	ws = append(ws, looseBys(d, r)...)
	ws = append(ws, earlyQuotes(d, r)...)
	ws = append(ws, parkedText(d, r.Crops)...)
	ws = append(ws, longQuotes(d, r)...)
	ws = append(ws, unmeasuredSizes(d)...)
	ws = append(ws, uncitedArrivals(d, r)...)
	ws = append(ws, coarseHook(d, r)...)
	ws = append(ws, borrowTimes(d)...)
	return ws
}

// filmTime finds a time on the film's clock in a sentence: seconds written
// to 3 decimals (as the CLI prints them), after at, by, from, until or till,
// in a range (2.5–6.5 s) or between two (between 2 and 3 s). A duration
// ("about 1 s", "0.2 s apart", "within 0.6 s") is none.
var filmTime = regexp.MustCompile(`(?i)\b\d+\.\d{3}\s*s\b|\b(?:at|by|from|until|till)\s+\d+(?:\.\d+)?\s*s\b|\b\d+(?:\.\d+)?\s*s?\s*(?:–|-|to)\s*\d+(?:\.\d+)?\s*s\b|\bbetween\s+\d+(?:\.\d+)?\s*s?\s+and\s+\d+(?:\.\d+)?\s*s\b`)

// borrowTimes warns when a borrow idea names a film time: an idea says what
// to copy and roughly how long it takes; the film's times belong to the
// beats, and a loose one there fails the onset rules.
func borrowTimes(d Draft) []Problem {
	ws := []Problem{}
	for i, x := range d.Breakdown.Borrow {
		if m := filmTime.FindString(x.Idea); m != "" {
			ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.borrow[%d].idea", i), Message: fmt.Sprintf(
				"names a film time (%q): a borrow idea says what to copy and roughly how long it takes (\"hold the finished line about 1 s\", \"land the cards 0.2 s apart\"), not when it happens in this film. "+
					"Describe the duration instead and leave the film's times to the beats.", m)})
		}
	}
	return ws
}

// transitionWords name kinds of transition; a sentence with one describes a
// scene change as that kind.
var transitionWords = []string{"cut", "cuts", "whip", "whips", "push", "pushes", "pull", "pulls", "slide", "slides",
	"crossfade", "crossfades", "cross", "dissolve", "dissolves", "fade", "fades", "wipe", "wipes", "zoom", "zooms"}

// uncertainKinds warns when a beat around a scene change whose kind is
// uncertain (confidence under SureKind) names a kind of transition in a
// sentence that doesn't say "uncertain", unless an uncertainty entry names a
// time in the change.
func uncertainKinds(d Draft, changes []Scene) []Problem {
	ws := []Problem{}
	for _, sc := range changes {
		tr := sc.Transition
		if tr == nil || tr.Confidence >= SureKind {
			continue
		}
		lo, hi := tr.From-0.5, tr.To+0.5
		if slices.ContainsFunc(d.Breakdown.Uncertainty, func(u string) bool { return namesTime(u, lo, hi) }) {
			continue
		}
		for i, b := range d.Breakdown.Beats {
			if b.EndSeconds <= lo || b.StartSeconds >= hi {
				continue
			}
			for _, s := range Sentences(b.Shot) {
				w := transitionWord(s)
				if w == "" || strings.Contains(strings.ToLower(s), "uncertain") {
					continue
				}
				ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.beats[%d].shot", i), Message: fmt.Sprintf(
					"calls a scene change a %q, but scene %d comes in by a measured %s with confidence %.2f, under %.1f: its kind is uncertain. "+
						"Say it is uncertain in the shot, or add an uncertainty entry naming its time (%s–%s s), and describe what the mid-change still shows.",
					w, sc.Index, tr.Kind, tr.Confidence, SureKind, secs(tr.From), secs(tr.To))})
				break
			}
		}
	}
	return ws
}

func transitionWord(s string) string {
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if slices.Contains(transitionWords, w) {
			return w
		}
	}
	return ""
}

// decimal is a number with a fractional part, as times are written.
var decimal = regexp.MustCompile(`\d+\.\d+`)

// namesTime says whether text names a time (a number with decimals) within
// lo..hi seconds.
func namesTime(text string, lo, hi float64) bool {
	for _, n := range decimal.FindAllString(text, -1) {
		if v, err := strconv.ParseFloat(n, 64); err == nil && v >= lo && v <= hi {
			return true
		}
	}
	return false
}

// measuredKeys are the parts the CLI fills in; a draft must leave them out.
var measuredKeys = []string{"key", "title", "url", "sourceUrl", "state", "video", "frameImages", "speechState", "unseen", "method", "sound", "palette"}

// Validate checks a draft against the rules the task file states and returns
// the draft and every problem found, all at once. The draft is complete and
// trustworthy only when there are no problems.
func Validate(raw []byte, r Rules) (Draft, []Problem) {
	c := &checker{r: r, frames: slices.Sorted(slices.Values(r.Frames))}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&v); err != nil {
		c.add("draft", "is not valid JSON: %v", err)
		return Draft{}, c.ps
	}
	if dec.More() {
		c.add("draft", "has more than one JSON value; write one object")
	}
	d := c.draft(v)
	for _, e := range c.early {
		if !c.beforeStart(d, e) {
			c.add(e.path, "%s lies outside this beat, which runs %s–%s s; cite a frame inside it, or the last still before its start (the still at a of a \"between a and b s\")",
				secs(e.t), secs(e.start), secs(e.end))
		}
	}
	// Checks on what the draft says, once it has parsed.
	c.ps = append(c.ps, typeSizes(d)...)
	c.ps = append(c.ps, lateOnsets(d, r)...)
	c.ps = append(c.ps, halfTyped(d, r)...)
	return d, c.ps
}

type checker struct {
	r      Rules
	frames []float64
	ps     []Problem
	early  []early
}

// early is a beat's citation before its start, judged once the whole draft
// is read (see beforeStart).
type early struct {
	path       string
	t          float64
	beat       int // the beat's index in the parsed beats
	start, end float64
}

func (c *checker) add(path, format string, a ...any) {
	c.ps = append(c.ps, Problem{Path: path, Message: fmt.Sprintf(format, a...)})
}

// absent stands for a key that is not in its object (null is nil).
type absent struct{}

func get(m map[string]any, k string) any {
	if v, ok := m[k]; ok {
		return v
	}
	return absent{}
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "a string"
	case float64:
		return "a number"
	case bool:
		return "a boolean"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

func (c *checker) wrong(path string, v any, want string) {
	if _, ok := v.(absent); ok {
		c.add(path, "is missing; it must be %s", want)
		return
	}
	c.add(path, "must be %s, not %s", want, kind(v))
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func index(path string, i int) string { return fmt.Sprintf("%s[%d]", path, i) }

// object checks v is an object with only the given keys.
func (c *checker) object(path string, v any, keys ...string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		c.wrong(path, v, "an object")
		return nil, false
	}
	extra := []string{}
	for k := range m {
		if !slices.Contains(keys, k) {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		if path == "" && slices.Contains(measuredKeys, k) {
			c.add(k, "is filled in by the CLI when the draft passes; leave it out")
			continue
		}
		c.add(join(path, k), "is not a field of the format; the fields here are %s", strings.Join(keys, ", "))
	}
	return m, true
}

func (c *checker) str(path string, v any) string {
	s, ok := v.(string)
	if !ok {
		c.wrong(path, v, "a non-empty string")
		return ""
	}
	if strings.TrimSpace(s) == "" {
		c.add(path, "is empty; it must be a non-empty string")
	}
	return s
}

func (c *checker) num(path string, v any) (float64, bool) {
	x, ok := v.(float64)
	if !ok {
		c.wrong(path, v, "a number of seconds")
	}
	return x, ok
}

func (c *checker) list(path string, v any) ([]any, bool) {
	xs, ok := v.([]any)
	if !ok {
		c.wrong(path, v, "a list")
	}
	return xs, ok
}

// at checks a claim's citations: a non-empty list of frame times, each a
// frame that was shown. It returns the times that are numbers.
func (c *checker) at(path string, v any) []float64 {
	xs, ok := v.([]any)
	if !ok {
		c.wrong(path, v, "a non-empty list of frame times")
		return nil
	}
	if len(xs) == 0 {
		c.add(path, "is empty; cite at least one frame time")
	}
	out := []float64{}
	first := map[string]int{} // a time, as written to 3 decimals → its first index
	for i, x := range xs {
		p := index(path, i)
		t, ok := x.(float64)
		if !ok {
			c.add(p, "must be a frame time in seconds, not %s", kind(x))
			continue
		}
		if j, dup := first[secs(t)]; dup {
			c.add(p, "%s is cited twice in this list (also at[%d]); cite each frame once", secs(t), j)
			continue
		}
		first[secs(t)] = i
		out = append(out, t)
		c.shown(p, t)
	}
	return out
}

// shown checks that t is the time of a frame that was shown.
func (c *checker) shown(path string, t float64) {
	i := sort.SearchFloat64s(c.frames, t)
	var near []float64
	if i > 0 {
		near = append(near, c.frames[i-1])
	}
	if i < len(c.frames) {
		near = append(near, c.frames[i])
	}
	for _, f := range near {
		if math.Abs(f-t) <= AtTolerance+1e-9 {
			return
		}
	}
	if len(near) == 0 {
		c.add(path, "%s is not a frame you were shown (no frames were shown; run retake-video breakdown first)", secs(t))
		return
	}
	s := make([]string, len(near))
	for k, f := range near {
		s[k] = secs(f)
	}
	c.add(path, "%s is not a frame you were shown (nearest: %s)", secs(t), strings.Join(s, ", "))
}

func (c *checker) draft(v any) Draft {
	var d Draft
	m, ok := c.object("", v, "breakdown", "acts", "model")
	if !ok {
		return d
	}
	d.Breakdown = c.breakdown("breakdown", get(m, "breakdown"))
	d.Acts = c.acts("acts", get(m, "acts"))
	d.Model = c.str("model", get(m, "model"))
	return d
}

func (c *checker) breakdown(path string, v any) Breakdown {
	var b Breakdown
	m, ok := c.object(path, v, "summary", "structure", "hook", "beats", "typeTreatment", "colourAndGround", "endCard", "borrow", "uncertainty")
	if !ok {
		return b
	}
	b.Summary = c.str(join(path, "summary"), get(m, "summary"))
	if _, isStr := get(m, "summary").(string); isStr && !strings.HasPrefix(b.Summary, c.r.Opening) {
		got := b.Summary
		if r := []rune(got); len(r) > len(c.r.Opening)+20 {
			got = string(r[:len(c.r.Opening)+20]) + "…"
		}
		c.add(join(path, "summary"), "must start with the measured opening %q; it starts %q", c.r.Opening, got)
	}

	p := join(path, "structure")
	if s, ok := c.object(p, get(m, "structure"), "type", "note", "at"); ok {
		b.Structure = Structure{Type: c.str(join(p, "type"), get(s, "type")), Note: c.str(join(p, "note"), get(s, "note")), At: c.at(join(p, "at"), get(s, "at"))}
	}
	p = join(path, "hook")
	if s, ok := c.object(p, get(m, "hook"), "onScreen", "whyItHolds", "at"); ok {
		b.Hook = Hook{OnScreen: c.str(join(p, "onScreen"), get(s, "onScreen")), WhyItHolds: c.str(join(p, "whyItHolds"), get(s, "whyItHolds")), At: c.at(join(p, "at"), get(s, "at"))}
	}
	b.Beats = c.beats(join(path, "beats"), get(m, "beats"))
	b.TypeTreatment = c.described(join(path, "typeTreatment"), get(m, "typeTreatment"))
	b.ColourAndGround = c.described(join(path, "colourAndGround"), get(m, "colourAndGround"))
	p = join(path, "endCard")
	if s, ok := c.object(p, get(m, "endCard"), "present", "description", "at"); ok {
		present, isBool := get(s, "present").(bool)
		if !isBool {
			c.wrong(join(p, "present"), get(s, "present"), "true or false")
		}
		b.EndCard = EndCard{Present: present, Description: c.str(join(p, "description"), get(s, "description")), At: c.at(join(p, "at"), get(s, "at"))}
		if isBool {
			c.endCandidate(p, b.EndCard)
		}
	}
	p = join(path, "borrow")
	b.Borrow = []Borrow{}
	if xs, ok := c.list(p, get(m, "borrow")); ok {
		if len(xs) == 0 {
			c.add(p, "is empty; give at least one idea to borrow")
		}
		for i, x := range xs {
			q := index(p, i)
			if s, ok := c.object(q, x, "idea", "at"); ok {
				b.Borrow = append(b.Borrow, Borrow{Idea: c.str(join(q, "idea"), get(s, "idea")), At: c.at(join(q, "at"), get(s, "at"))})
			}
		}
	}
	p = join(path, "uncertainty")
	b.Uncertainty = []string{}
	if xs, ok := c.list(p, get(m, "uncertainty")); ok {
		for i, x := range xs {
			b.Uncertainty = append(b.Uncertainty, c.str(index(p, i), x))
		}
	}
	return b
}

func (c *checker) described(path string, v any) Described {
	s, ok := c.object(path, v, "description", "at")
	if !ok {
		return Described{}
	}
	return Described{Description: c.str(join(path, "description"), get(s, "description")), At: c.at(join(path, "at"), get(s, "at"))}
}

// span is one beat's or act's time range, for the coverage check; ok is
// false when either end is not a number.
type span struct {
	start, end float64
	ok         bool
}

func (c *checker) spanOf(path string, m map[string]any) span {
	s, ok1 := c.num(join(path, "startSeconds"), get(m, "startSeconds"))
	e, ok2 := c.num(join(path, "endSeconds"), get(m, "endSeconds"))
	return span{s, e, ok1 && ok2}
}

func (c *checker) beats(path string, v any) []Beat {
	out := []Beat{}
	xs, ok := c.list(path, v)
	if !ok {
		return out
	}
	if len(xs) == 0 {
		c.add(path, "is empty; the beats must cover the film from 0 to %s s", secs(c.r.Duration))
		return out
	}
	spans := make([]span, len(xs))
	for i, x := range xs {
		p := index(path, i)
		m, ok := c.object(p, x, "startSeconds", "endSeconds", "purpose", "shot", "onScreenText", "at")
		if !ok {
			continue
		}
		sp := c.spanOf(p, m)
		spans[i] = sp
		b := Beat{StartSeconds: sp.start, EndSeconds: sp.end}
		b.Purpose = c.str(join(p, "purpose"), get(m, "purpose"))
		if _, isStr := get(m, "purpose").(string); isStr && b.Purpose != "" && !slices.Contains(Purposes, b.Purpose) {
			c.add(join(p, "purpose"), "%q is not a beat purpose; use one of %s", b.Purpose, strings.Join(Purposes, ", "))
		}
		b.Shot = c.str(join(p, "shot"), get(m, "shot"))
		switch t := get(m, "onScreenText").(type) {
		case nil:
		case string:
			if strings.TrimSpace(t) == "" {
				c.add(join(p, "onScreenText"), "is empty; write null when there is no text on screen")
			}
			b.OnScreenText = &t
		default:
			c.wrong(join(p, "onScreenText"), t, "the text on screen as a string (several joined with \"; \"), or null for none")
		}
		ap := join(p, "at")
		b.At = c.at(ap, get(m, "at"))
		for k, t := range b.At {
			switch {
			case !sp.ok:
			case t > sp.end+0.0005:
				c.add(index(ap, k), "%s lies outside this beat, which runs %s–%s s; cite a frame inside it", secs(t), secs(sp.start), secs(sp.end))
			case t < sp.start-0.0005:
				// Judged once every citation is known (see beforeStart).
				c.early = append(c.early, early{path: index(ap, k), t: t, beat: len(out), start: sp.start, end: sp.end})
			}
		}
		out = append(out, b)
	}
	c.covers(path, "beat", spans)
	return out
}

func (c *checker) acts(path string, v any) []Act {
	out := []Act{}
	xs, ok := c.list(path, v)
	if !ok {
		return out
	}
	if len(xs) < MinActs || len(xs) > MaxActs {
		c.add(path, "has %d acts; there must be %d to %d", len(xs), MinActs, MaxActs)
	}
	if len(xs) == 0 {
		return out
	}
	spans := make([]span, len(xs))
	for i, x := range xs {
		p := index(path, i)
		m, ok := c.object(p, x, "title", "startSeconds", "endSeconds")
		if !ok {
			continue
		}
		a := Act{Title: c.str(join(p, "title"), get(m, "title"))}
		spans[i] = c.spanOf(p, m)
		a.StartSeconds, a.EndSeconds = spans[i].start, spans[i].end
		out = append(out, a)
	}
	c.covers(path, "act", spans)
	c.titleCardActs(path, out)
	return out
}

// titleCardActs checks that, with two or more title cards, an act starts
// at each one, within EdgeTolerance. With more cards than acts can be, each
// act starts at one instead.
func (c *checker) titleCardActs(path string, acts []Act) {
	cards := c.r.TitleCards
	if len(cards) < 2 || len(acts) == 0 {
		return
	}
	near := func(t float64, at []float64) bool {
		return slices.ContainsFunc(at, func(x float64) bool { return math.Abs(x-t) <= EdgeTolerance+1e-9 })
	}
	list := make([]string, len(cards))
	for i, t := range cards {
		list[i] = secs(t)
	}
	all := strings.Join(list, ", ")
	if len(cards) > MaxActs {
		for i, a := range acts {
			if !near(a.StartSeconds, cards) {
				c.add(join(index(path, i), "startSeconds"), "%s is not at a title card; the film has %d title cards (at %s s), more than %d acts can start at, so each act starts at one",
					secs(a.StartSeconds), len(cards), all, MaxActs)
			}
		}
		return
	}
	starts := make([]float64, len(acts))
	for i, a := range acts {
		starts[i] = a.StartSeconds
	}
	for _, t := range cards {
		if !near(t, starts) {
			c.add(path, "no act starts at the title card at %s s; the film has %d title cards (at %s s), and an act starts at each one (within %g s)",
				secs(t), len(cards), all, EdgeTolerance)
		}
	}
}

// covers checks that spans run in order, each after the last with no gap or
// overlap, from 0 to the film's end, all within EdgeTolerance.
func (c *checker) covers(path, what string, spans []span) {
	tol := EdgeTolerance + 1e-9
	for i, s := range spans {
		if !s.ok {
			continue
		}
		p := index(path, i)
		if s.end <= s.start {
			c.add(join(p, "endSeconds"), "%s is not after startSeconds %s; a %s must end after it starts", secs(s.end), secs(s.start), what)
		}
		if i == 0 {
			if math.Abs(s.start) > tol {
				c.add(join(p, "startSeconds"), "%s is not 0; the first %s must start at 0", secs(s.start), what)
			}
		} else if prev := spans[i-1]; prev.ok {
			switch d := s.start - prev.end; {
			case d > tol:
				c.add(join(p, "startSeconds"), "%s leaves a gap of %s s after %s, which ends at %s; start where it ends", secs(s.start), secs(d), index(path, i-1), secs(prev.end))
			case d < -tol:
				c.add(join(p, "startSeconds"), "%s overlaps %s, which ends at %s, by %s s; start where it ends", secs(s.start), index(path, i-1), secs(prev.end), secs(-d))
			}
		}
		if i == len(spans)-1 && math.Abs(s.end-c.r.Duration) > tol {
			c.add(join(p, "endSeconds"), "%s is not the film's end; the last %s must end at %s s", secs(s.end), what, secs(c.r.Duration))
		}
	}
}
