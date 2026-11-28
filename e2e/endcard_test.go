package e2e

import (
	"fmt"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type endCardOut struct {
	From         float64 `json:"from"`
	To           float64 `json:"to"`
	Still        float64 `json:"still"`
	StartSampled bool    `json:"startSampled"`
	ScaleIn      *struct {
		From    float64 `json:"from"`
		To      float64 `json:"to"`
		Scale   float64 `json:"scale"`
		By      string  `json:"by"`
		FromBox *boxOut `json:"fromBox"`
		ToBox   *boxOut `json:"toBox"`
	} `json:"scaleIn"`
}

// noEndCard is an endCard saying there is none (description), cited at
// at; against the film's end-card candidate it names its span and says it
// is not a sign-off, as validate requires.
func noEndCard(p prepareOut, description string, at float64) map[string]any {
	if k := p.EndCard; k != nil {
		description = fmt.Sprintf("%s: the picture held %.3f–%.3f s is not a sign-off", description, k.From, k.To)
	}
	return map[string]any{"present": false, "description": description, "at": []any{at}}
}

// Prepare and the task file name the end-card candidate, the last held
// picture that isn't plain, with its span and a sampled still inside it;
// a film whose last picture moves has none.
func TestPrepareNamesTheEndCardCandidate(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		f        testkit.Film
		from, to float64 // the candidate's span; to 0: none
	}{
		// The card holds from its cut at 3 s to the end; its small link
		// arriving at 7 s is no new picture.
		{testkit.FilmEndCard, 3, 9},
		// Still bars from 4 s to the end.
		{testkit.FilmCuts, 4, 6},
		// The radial wipe lands on the moving pattern.
		{testkit.FilmRadial, 0, 0},
	} {
		t.Run(tc.f.Name, func(t *testing.T) {
			t.Parallel()
			e := testkit.New(t)
			p := testkit.JSON[struct {
				EndCard *endCardOut `json:"endCard"`
				Task    string      `json:"task"`
			}](e, "breakdown", tc.f.Path(t), "--full")
			compact := testkit.JSON[map[string]any](e, "breakdown", tc.f.Path(t))
			if _, ok := compact["endCard"]; !ok {
				t.Errorf("compact output lacks endCard: %v", compact)
			}
			task := readTask(t, prepareOut{Task: p.Task})
			if !strings.Contains(task, "## End card") {
				t.Fatalf("task file lacks the End card section:\n%s", task)
			}
			if tc.to == 0 {
				if p.EndCard != nil || compact["endCard"] != nil {
					t.Errorf("the last picture moves: candidate %+v, want none", p.EndCard)
				}
				return
			}
			k := p.EndCard
			if k == nil || !near(k.From, tc.from, 2*tc.f.Frame()) || !near(k.To, tc.to, tc.f.Frame()) {
				t.Fatalf("candidate %+v, want %.2f-%.2f s", k, tc.from, tc.to)
			}
			if k.Still < k.From || k.Still >= k.To {
				t.Errorf("candidate still %.3f s, want a sampled frame inside %.3f-%.3f s", k.Still, k.From, k.To)
			}
			if span := fmt.Sprintf("from %.3f to %.3f s", k.From, k.To); !strings.Contains(task, span) || !strings.Contains(task, fmt.Sprintf("still at %.3f s", k.Still)) {
				t.Errorf("task file's End card section lacks %q and its still:\n%s", span, task)
			}
		})
	}
}

// With an end-card candidate, present false fails validate, saying to look
// at its still; it passes when present is true, or when the description
// names the candidate's span and says it is not a sign-off.
func TestPresentFalseAgainstAnEndCardCandidateFails(t *testing.T) {
	t.Parallel()
	const path = "breakdown.endCard.present"
	e, film, p, d := preparedCuts(t) // ends on still bars, 4-6 s
	ec := d["breakdown"].(map[string]any)["endCard"].(map[string]any)
	ec["present"], ec["description"] = false, "the film ends on bars"
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), path, "end-card candidate", "4.000", "6.000", "still at", "not a sign-off")

	// Naming the span without saying it isn't a sign-off is not enough.
	ec["description"] = "the bars hold from 4.000 to 6.000 s"
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), path, "end-card candidate")

	ec["description"] = "the bars held 4.000–6.000 s are not a sign-off: a test pattern"
	writeDraft(t, p, d)
	e.MustRun("validate", film)

	ec["present"], ec["description"] = true, "the bars, held as the close"
	writeDraft(t, p, d)
	e.MustRun("validate", film)

	// A film whose last picture moves has no candidate: present false passes.
	film = testkit.FilmRadial.Path(t)
	p = prepare(t, e, film)
	writeDraft(t, p, sceneDraft(t, p, nil, nil))
	e.MustRun("validate", film)
}
