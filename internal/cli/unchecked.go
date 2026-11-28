package cli

import (
	"fmt"
	"strings"

	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

// uncheckedShown is how many unchecked claims the note quotes.
const uncheckedShown = 8

// uncheckedClaims is the note on the draft's claims no checker has seen:
// new or changed since the list last marked sent with claims --sent (every
// claim when none was), as a warning at "claims"; nil when every claim is
// as sent.
func uncheckedClaims(film store.Film, ms filmMeasures) (*bd.Problem, error) {
	sent := sentClaims(film)
	since, err := unsent(film, ms, sent)
	if err != nil || len(since) == 0 {
		return nil, err
	}
	q := quoteArg(filmArg(film))
	shown := since[:min(len(since), uncheckedShown)]
	more := ""
	if len(since) > len(shown) {
		more = fmt.Sprintf(" | and %d more", len(since)-len(shown))
	}
	if sent == nil {
		return &bd.Problem{Path: "claims", Message: fmt.Sprintf(
			"no claims list was marked sent to the checker, so none of the %s has been checked: run retake-video claims %s, give the checker claims.md with its brief, run retake-video claims %s --sent right after, act on its answers, then validate again.",
			plural(len(since), "claim"), q, q)}, nil
	}
	return &bd.Problem{Path: "claims", Message: fmt.Sprintf(
		"%s changed since the last list marked sent to the checker (claims --sent), so no checker has seen %s: %s%s. "+
			"Run retake-video claims %s --changed, give the checker %s with its brief, run retake-video claims %s --sent right after, act on its answers, then validate again.",
		plural(len(since), "claim"), map[bool]string{true: "it", false: "them"}[len(since) == 1], strings.Join(shown, " | "), more, q, bd.ChangedFile, q)}, nil
}
