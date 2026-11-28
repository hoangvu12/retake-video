// Package bd is the direction breakdown: its measured summary opening, the
// task file an agent writes the draft from, and the rules validate enforces.
package bd

import (
	"fmt"
	"math"
)

// Files in the film folder written or read by the breakdown commands.
const (
	TaskFile    = "task.md"      // what the agent reads (prepare writes it)
	DraftFile   = "draft.json"   // what the agent writes
	ClaimsFile  = "claims.md"    // the agent's claims list for the blind re-check
	SampledFile = "sampled.json" // the sampled frames and unseen stretches
	SampledDir  = "sampled"      // the sampled frames, 960 px JPEGs
	FrameWidth  = 960
)

// ClaimsListFile keeps the claims last sent to the checker, for claims
// --changed; ChangedFile lists only the claims new or changed since;
// WrittenFile keeps the claims as they stood when the last list was written,
// which claims --sent makes the list sent.
const (
	ClaimsListFile = "claims.json"
	ChangedFile    = "claims-changed.md"
	WrittenFile    = "claims-written.json"
)

// Rules validate enforces. The task file states them with these values.
const (
	// AtTolerance: an `at` value cites a frame if it is this close to one.
	AtTolerance = 0.01
	// EdgeTolerance: beats and acts must start at 0 and end at the film's
	// end, and meet each other, within this many seconds.
	EdgeTolerance = 0.05
	MinActs       = 1
	MaxActs       = 4
)

// Purposes are the beat purposes validate accepts.
var Purposes = []string{"hook", "claim", "proof", "feature", "reveal", "brand", "cta"}

// Opening is the summary's measured first sentence, in posts.design's words:
//
//	"27.3 s, 16:9, 9 scenes, a change every 3.0 s."
//
// dur is the film's measured length in seconds, w×h its frame size and
// scenes the scene count. Both numbers are rounded half away from zero to
// one decimal; the change rate is dur/scenes before rounding. A film of one
// scene has no change rate: "8.0 s, 1:1, 1 scene."
func Opening(dur float64, w, h, scenes int) string {
	if scenes <= 1 {
		return fmt.Sprintf("%s s, %s, 1 scene.", oneDecimal(dur), Aspect(w, h))
	}
	return fmt.Sprintf("%s s, %s, %d scenes, a change every %s s.",
		oneDecimal(dur), Aspect(w, h), scenes, oneDecimal(dur/float64(scenes)))
}

func oneDecimal(x float64) string {
	return fmt.Sprintf("%.1f", math.Round(x*10)/10)
}

// aspects are the named aspect ratios a frame size snaps to.
var aspects = []struct{ w, h int }{
	{16, 9}, {9, 16}, {1, 1}, {4, 5}, {5, 4}, {4, 3}, {3, 4}, {3, 2}, {2, 3}, {21, 9}, {2, 1}, {1, 2},
}

// aspectSnap is how close (relative) w/h must be to a named ratio to take
// its name.
const aspectSnap = 0.02

// Aspect names the shape of a w×h frame: a common ratio ("16:9", "9:16",
// "1:1", "4:5", "4:3", "21:9", …) when within 2 % of it, otherwise the
// ratio to two decimals with the short side as 1 ("1.83:1", "1:1.83").
func Aspect(w, h int) string {
	if w <= 0 || h <= 0 {
		return "unknown aspect"
	}
	r := float64(w) / float64(h)
	for _, a := range aspects {
		if math.Abs(r/(float64(a.w)/float64(a.h))-1) <= aspectSnap {
			return fmt.Sprintf("%d:%d", a.w, a.h)
		}
	}
	if r >= 1 {
		return fmt.Sprintf("%.2f:1", r)
	}
	return fmt.Sprintf("1:%.2f", 1/r)
}
