package bd

import (
	"math"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"regexp"
	"strconv"
)

// EndCandidate is the film's end-card candidate (see analyze.EndCard): the
// last held picture that isn't plain, From to To seconds, and Still, the
// sampled frame inside it to look at (0 when none falls inside). It starts
// where the picture stops changing; ScaleIn is the picture growing,
// shrinking or moving into place just before (nil for none), and
// StartSampled says a sampled frame shows its start.
type EndCandidate struct {
	From         float64          `json:"from"`
	To           float64          `json:"to"`
	Still        float64          `json:"still"`
	StartSampled bool             `json:"startSampled"`
	ScaleIn      *analyze.ScaleIn `json:"scaleIn,omitempty"`
}

// notSignOff is a description saying the held picture is not a sign-off.
var notSignOff = regexp.MustCompile(`(?i)\b(?:not|isn't|isn’t)\s+a\s+(?:brand\s+)?sign-?off`)

// secondsIn are the numbers written in s.
var secondsIn = regexp.MustCompile(`\d+(?:\.\d+)?`)

// spanNamed says whether s names the span from-to: a number within
// EdgeTolerance of each end.
func spanNamed(s string, from, to float64) bool {
	var a, b bool
	for _, n := range secondsIn.FindAllString(s, -1) {
		x, err := strconv.ParseFloat(n, 64)
		if err != nil {
			continue
		}
		a = a || math.Abs(x-from) <= EdgeTolerance+1e-9
		b = b || math.Abs(x-to) <= EdgeTolerance+1e-9
	}
	return a && b
}

// endCandidate checks endCard (at path) against the film's end-card
// candidate: present false is a problem unless the description names the
// candidate's span and says it is not a sign-off.
func (c *checker) endCandidate(path string, e EndCard) {
	k := c.r.EndCard
	if k == nil || e.Present || spanNamed(e.Description, k.From, k.To) && notSignOff.MatchString(e.Description) {
		return
	}
	look := "fetch a still inside it with retake-video frames and look at it"
	if k.Still > 0 {
		look = "look at its still at " + secs(k.Still) + " s"
	}
	c.add(join(path, "present"), "is false, but the film's last held picture, %s to %s s (%.1f s), is an end-card candidate: %s. "+
		"Set present to true and describe it unless it isn't a brand sign-off (a held logo, emblem or wordmark, with or without words, is one). "+
		"If it isn't one, the description must name its span (%s–%s s), say it is not a sign-off, and say what it is.",
		secs(k.From), secs(k.To), k.To-k.From, look, secs(k.From), secs(k.To))
}
