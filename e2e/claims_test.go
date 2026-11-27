package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type claimsOut struct {
	Claims string `json:"claims"`
	Count  int    `json:"count"`
	// Unresolved are the cited times no still on disk shows.
	Unresolved []float64 `json:"unresolved"`
	Next       []string  `json:"next"`
}

// claimLines splits claims.md into its numbered claims: each claim's text
// line with the still paths listed under it.
func claimLines(t *testing.T, md string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	var cur string
	num := regexp.MustCompile(`^\d+\. `)
	for _, l := range strings.Split(md, "\n") {
		switch {
		case num.MatchString(l):
			cur = num.ReplaceAllString(l, "")
			out[cur] = []string{}
		case cur != "" && strings.HasPrefix(l, "   - "):
			out[cur] = append(out[cur], strings.TrimPrefix(l, "   - "))
		case strings.HasPrefix(l, "#"):
			cur = ""
		}
	}
	return out
}

// claimWith is the claim line holding text, and its stills.
func claimWith(t *testing.T, claims map[string][]string, text string) (string, []string) {
	t.Helper()
	for l, stills := range claims {
		if strings.Contains(l, text) {
			return l, stills
		}
	}
	t.Fatalf("no claim holds %q; claims %v", text, claims)
	return "", nil
}

// `claims` writes every sentence of the draft's judgement, word for word,
// one numbered line each with the full paths of the stills it cites
// (sampled, fetched with frames, or from look), and the measured scene
// changes in a block of their own that the checker does not judge.
func TestClaimsListsEverySentenceWithTheStillsItCites(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	bd := d["breakdown"].(map[string]any)
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	// A look crop at the first frame, cited for the type.
	lk := testkit.JSON[lookOut](e, "look", film, fmt.Sprintf("%.3f", first), "--crop", "10,10,50,50")
	bd["summary"] = p.SummaryOpening + " A test pattern cuts to blue. Then it cuts to bars, e.g. SMPTE bars."
	bd["hook"].(map[string]any)["whyItHolds"] = "It moves from the first frame. Nothing else does."
	bd["typeTreatment"] = map[string]any{"description": "There is no type at all.", "at": []any{first}}
	beatAt(d, 1)["onScreenText"] = "BLUE; NOW"
	writeDraft(t, p, d)

	out := testkit.JSON[claimsOut](e, "claims", film)
	if out.Claims != filepath.Join(p.Folder, "claims.md") || len(out.Unresolved) != 0 {
		t.Fatalf("claims output %+v, want claims.md in %s and every cited time resolved", out, p.Folder)
	}
	b, err := os.ReadFile(out.Claims)
	if err != nil {
		t.Fatal(err)
	}
	md := string(b)
	claims := claimLines(t, md)
	if out.Count != len(claims) {
		t.Errorf("count %d, but claims.md numbers %d claims", out.Count, len(claims))
	}
	stillOf := func(sec float64) string {
		for _, fr := range p.Frames {
			if fr.Seconds == sec {
				return fr.Path
			}
		}
		t.Fatalf("no sampled frame at %.3f", sec)
		return ""
	}
	// Each sentence on its own line, word for word, with its stills.
	for _, tc := range []struct {
		text   string
		stills []string
	}{
		{"A test pattern cuts to blue.", []string{stillOf(first), stillOf(last)}},
		{"Then it cuts to bars, e.g. SMPTE bars.", []string{stillOf(first), stillOf(last)}},
		{"It moves from the first frame.", []string{stillOf(first)}},
		{"Nothing else does.", []string{stillOf(first)}},
		{"a moving test pattern", []string{stillOf(first)}},
		{"There is no type at all.", []string{stillOf(first), lk.Path}},
		{`"BLUE"`, nil},
		{`"NOW"`, nil},
		{"feature-tour", []string{stillOf(first), stillOf(last)}},
		{"three held pictures", nil},
		{"saturated test colours", nil},
		{"the film ends on bars", []string{stillOf(last)}},
		{"hold each picture for 2 s", []string{stillOf(first)}},
		{"Pattern", nil},
		{"Colour", nil},
		{"claim", nil},
	} {
		line, stills := claimWith(t, claims, tc.text)
		if len(stills) == 0 {
			t.Errorf("claim %q lists no stills", line)
		}
		for _, s := range tc.stills {
			if !slices.Contains(stills, s) {
				t.Errorf("claim %q lists stills %v, want %s among them", line, stills, s)
			}
		}
	}
	if line, _ := claimWith(t, claims, "endCard.present"); !strings.Contains(line, "false") {
		t.Errorf("end card claim %q should say present is false", line)
	}
	// The measured opening and the scene changes are context, not claims.
	if _, ok := claims[p.SummaryOpening]; ok || strings.Count(md, p.SummaryOpening) != 1 {
		t.Errorf("the measured opening should appear once, outside the numbered claims:\n%s", md)
	}
	i := strings.Index(md, "Measured, don't check")
	if i < 0 {
		t.Fatalf("claims.md lacks the measured block:\n%s", md)
	}
	for _, sc := range p.Scenes[1:] {
		if row := fmt.Sprintf("| %d | %.3f | %s |", sc.Index, sc.Start, sc.Transition.Kind); !strings.Contains(md[i:], row) {
			t.Errorf("measured block lacks scene %d's row %q:\n%s", sc.Index, row, md[i:])
		}
	}
	// So is the camera's measured motion, which a claim may take from the
	// task file's camera table.
	rows := 0
	for _, sc := range p.Scenes {
		for _, c := range sc.Camera {
			rows++
			if row := fmt.Sprintf("| %d | %.3f | %.3f | %s | %.1f |", sc.Index, c.From, c.To, c.Move, c.Amount); !strings.Contains(md[i:], row) {
				t.Errorf("measured block lacks the camera row %q:\n%s", row, md[i:])
			}
		}
	}
	if rows == 0 {
		t.Fatalf("the cuts film's scenes list no camera motion: %+v", p.Scenes)
	}
}

// A cited time no still shows is listed as unresolved, and claims.md says so
// under the claim.
func TestClaimsNamesACitedTimeWithNoStill(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	d["breakdown"].(map[string]any)["borrow"] = []any{map[string]any{"idea": "cut on the beat", "at": []any{1.111}}}
	writeDraft(t, p, d)
	out := testkit.JSON[claimsOut](e, "claims", film)
	if len(out.Unresolved) != 1 || out.Unresolved[0] != 1.111 {
		t.Fatalf("unresolved %v, want [1.111]", out.Unresolved)
	}
	b, _ := os.ReadFile(out.Claims)
	_, stills := claimWith(t, claimLines(t, string(b)), "cut on the beat")
	if len(stills) != 1 || !strings.Contains(stills[0], "1.111") || !strings.Contains(stills[0], "no still") {
		t.Errorf("stills under the claim %v, want one line saying no still shows 1.111", stills)
	}
}
