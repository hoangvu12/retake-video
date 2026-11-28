package bd

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Arrival is a moment text or a mark arrives on screen, measured frame by
// frame on a held picture: from its first frame to its last (several
// joined when close: letters typing on), in Scene, with Box the region
// that changed (x, y, w, h in % of the frame; nil: not placed).
type Arrival struct {
	Scene int         `json:"scene"`
	From  float64     `json:"from"`
	To    float64     `json:"to"`
	Box   *[4]float64 `json:"box"`
	// Leaving says more ink went than came over most of it: mostly
	// something leaving (or moving off), not arriving.
	Leaving bool `json:"leaving,omitempty"`
}

// ArrivalWindow is how long after an arrival a still cited by its beat
// shows it: a still from its first frame to this much after its last.
const ArrivalWindow = 0.5

// The hook is the first one or two seconds: a first beat over CoarseHook
// seconds with an arrival or changing stretch starting after its first
// HookLead seconds lumps a later change into the hook.
const (
	CoarseHook = 3.0
	HookLead   = 1.5
)

// where says where an arrival is, with a look crop around it (a margin of
// 2 % each side).
func (a Arrival) where() string {
	if a.Box == nil {
		return "not placed"
	}
	b := *a.Box
	x0, y0 := math.Max(0, b[0]-2), math.Max(0, b[1]-2)
	x1, y1 := math.Min(100, b[0]+b[2]+2), math.Min(100, b[1]+b[3]+2)
	return fmt.Sprintf("x %.0f–%.0f %%, y %.0f–%.0f %% (`--crop %.0f,%.0f,%.0f,%.0f`)", b[0], b[0]+b[2], b[1], b[1]+b[3],
		x0, y0, x1-x0, y1-y0)
}

// uncitedArrivals warns, once per beat, on the arrivals inside a beat with
// no still the beat cites from the arrival's first frame to ArrivalWindow
// after its last (within the beat): a visible change the beat skips.
func uncitedArrivals(d Draft, r Rules) []Problem {
	ws := []Problem{}
	for i, b := range d.Breakdown.Beats {
		var missed []string
		var first *Arrival
		for k, a := range r.Arrivals {
			if a.From < b.StartSeconds-0.0005 || a.From >= b.EndSeconds-0.0005 {
				continue
			}
			to := math.Min(a.To+ArrivalWindow, b.EndSeconds)
			seen := false
			for _, t := range b.At {
				seen = seen || t >= a.From-AtTolerance-1e-9 && t <= to+AtTolerance+1e-9
			}
			if seen {
				continue
			}
			if first == nil {
				first = &r.Arrivals[k]
			}
			span := secs(a.From)
			if a.To > a.From+0.0005 {
				span += "–" + secs(a.To)
			}
			where := a.where()
			if a.Leaving {
				where = "leaving: " + where
			}
			missed = append(missed, fmt.Sprintf("%s s (scene %d, %s)", span, a.Scene, where))
		}
		if first == nil {
			continue
		}
		to := math.Min(first.To+ArrivalWindow, b.EndSeconds)
		ws = append(ws, Problem{Path: fmt.Sprintf("breakdown.beats[%d].at", i), Message: fmt.Sprintf(
			"text or a mark arrives in this beat at %s, but the beat cites no still from it to %g s after it: a visible change it may skip. "+
				"Open a still just after each (retake-video frames <film> %d --from %s --to %s fetches the first), read what arrived with look and the crop given, "+
				"describe it in the shot (quoting any text) and cite that still; if it shows no real change, cite it anyway and say so in one short uncertainty line.",
			strings.Join(missed, "; "), ArrivalWindow, first.Scene, secs(first.From), secs(to))})
	}
	return ws
}

// coarseHook warns when the first beat runs over CoarseHook seconds and
// something arrives in it (an arrival or a changing stretch starting) after
// its first HookLead seconds: the hook is the opening moment, and the later
// change starts a beat of its own.
func coarseHook(d Draft, r Rules) []Problem {
	if len(d.Breakdown.Beats) == 0 {
		return []Problem{}
	}
	b := d.Breakdown.Beats[0]
	if b.EndSeconds-b.StartSeconds <= CoarseHook {
		return []Problem{}
	}
	at := math.Inf(1)
	later := func(t float64) bool { return t > b.StartSeconds+HookLead && t < b.EndSeconds-0.0005 }
	for _, a := range r.Arrivals {
		if later(a.From) && !a.Leaving {
			at = math.Min(at, a.From)
		}
	}
	// A changing stretch counts at its start only when no measured arrival
	// in it says when things came.
	for _, c := range r.Changing {
		timed := slices.ContainsFunc(r.Arrivals, func(a Arrival) bool { return a.From >= c.From-0.0005 && a.From <= c.To+0.0005 })
		if later(c.From) && !timed {
			at = math.Min(at, c.From)
		}
	}
	if math.IsInf(at, 1) {
		return []Problem{}
	}
	return []Problem{{Path: "breakdown.beats[0]", Message: fmt.Sprintf(
		"the first beat, the hook, runs %s–%s s (over %g s), and something arrives in it at %s s, after its first %g s: the hook is the opening moment. "+
			"End the hook beat at a still you cite before %s s and start the next beat there, describing what arrives in that beat.",
		secs(b.StartSeconds), secs(b.EndSeconds), CoarseHook, secs(at), HookLead, secs(at))}}
}

// arrivals writes the task file's Arrivals section.
func (t Task) arrivals(p func(string, ...any)) {
	p("## Arrivals (measured)\n\n")
	if len(t.Arrivals) == 0 {
		p("None measured: no text or mark arrived on a held picture.\n\n")
		return
	}
	p("Moments text or a mark arrived on a held picture (a line typing on, a label landing, an item popping in, a window or menu opening in one frame), measured frame by frame: `from` is the first frame showing it, `to` the last of those close together, and `where` the box around what changed, in %% of the frame, with a `look --crop` to read it. ")
	p("For each, the beat it falls in cites a still from its `from` to %g s after its `to` and says what arrived, quoting any text (`validate` warns otherwise). ", ArrivalWindow)
	p("If that still shows no real change (some arrivals are faint shifts), cite it anyway and say so in one short `uncertainty` line naming the time. ")
	p("A row marked leaving is a moment where far more ink went than came (a headline typing off, a part sliding away, a menu closing): describe what goes there, never as something arriving.\n\n")
	p("| scene | from | to | where |\n|---|---|---|---|\n")
	for _, a := range t.Arrivals {
		where := a.where()
		if a.Leaving {
			where = "leaving: " + where
		}
		p("| %d | %s | %s | %s |\n", a.Scene, secs(a.From), secs(a.To), where)
	}
	p("\n")
}
