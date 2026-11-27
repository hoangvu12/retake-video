package bd

import "math"

// EdgeSpan is how much of a scene before each scene change is fetched every
// frame: short states just before a cut (a bracket flashing on, a ring
// shrinking for a few frames) fall between the stills otherwise.
const EdgeSpan = 0.5

// FrameStep is the --step that fetches every frame at fps: one frame's
// length, to 4 decimals (0 when fps is unknown).
func FrameStep(fps float64) float64 {
	if fps <= 0 {
		return 0
	}
	return math.Round(10000/fps) / 10000
}

// edgeLooks are the runs fetching every frame over the last EdgeSpan of
// each scene before a scene change, up to where the change begins, or
// through a dissolve or crossfade (see throughFade).
func edgeLooks(scenes []Scene, fps float64) []Closer {
	step := FrameStep(fps)
	if step == 0 {
		return nil
	}
	var out []Closer
	for i, s := range scenes {
		if i == 0 || s.Transition == nil {
			continue
		}
		prev := scenes[i-1]
		to := min(s.Transition.From, s.Start)
		if c := (Closer{Scene: prev.Index, From: max(prev.Start, to-EdgeSpan), To: throughFade(*s.Transition), Step: step}); c.To-c.From > 0.0005 {
			out = append(out, c)
		}
	}
	return out
}

// edgeRun says whether a closer run is one of edgeLooks': every frame.
func edgeRun(c Closer) bool { return c.Step > 0 && c.Step < DenseStep/1.5 }

// throughFade is where a run of stills before the scene change tr ends: a
// dissolve or crossfade runs on to the frame its evidence names (the plain
// ground, the double image), so text still typing as the picture fades is
// seen; any other change at its start.
func throughFade(tr Transition) float64 {
	if (tr.Kind == "dissolve" || tr.Kind == "crossfade") && tr.Still > tr.From && tr.Still < tr.To {
		return tr.Still
	}
	return min(tr.From, tr.To)
}
