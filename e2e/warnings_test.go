package e2e

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type warnedOut struct {
	validateOut
	Warnings []problemOut `json:"warnings"`
}

// warningsAt validates the draft d, which must pass, and returns its warnings
// at path.
func warningsAt(t *testing.T, e *testkit.Env, film string, p prepareOut, d map[string]any, path string) []problemOut {
	t.Helper()
	writeDraft(t, p, d)
	var v warnedOut
	e.MustRun("validate", film).Decode(t, &v)
	if !v.Valid {
		t.Fatalf("validate %+v: want a pass", v)
	}
	var out []problemOut
	for _, w := range v.Warnings {
		if w.Path == path {
			out = append(out, w)
		}
	}
	return out
}

func wantWarning(t *testing.T, ws []problemOut, words ...string) {
	t.Helper()
	if len(ws) != 1 {
		t.Fatalf("warnings %+v, want one", ws)
	}
	for _, w := range words {
		if !strings.Contains(ws[0].Message, w) {
			t.Errorf("warning %q should say %q", ws[0].Message, w)
		}
	}
}

// sceneDraft is a valid draft with one beat and one act per scene, each beat
// citing the frames sampled inside it and showing texts[i] (nil: none).
func sceneDraft(t *testing.T, p prepareOut, texts ...any) map[string]any {
	t.Helper()
	if len(texts) != len(p.Scenes) {
		t.Fatalf("%d texts for %d scenes", len(texts), len(p.Scenes))
	}
	var bs, acts []any
	for i, sc := range p.Scenes {
		var at []any
		for _, fr := range p.Frames {
			if fr.Seconds >= sc.Start && fr.Seconds < sc.End {
				at = append(at, fr.Seconds)
			}
		}
		if len(at) == 0 {
			t.Fatalf("no sampled frame in scene %d: %+v", sc.Index, p.Frames)
		}
		bs = append(bs, map[string]any{"startSeconds": sc.Start, "endSeconds": sc.End, "purpose": "proof",
			"shot": "a full-frame test picture", "onScreenText": texts[i], "at": at})
		acts = append(acts, map[string]any{"title": "Part", "startSeconds": sc.Start, "endSeconds": sc.End})
	}
	first, last := p.Frames[0].Seconds, p.Frames[len(p.Frames)-1].Seconds
	return map[string]any{
		"breakdown": map[string]any{
			"summary":         p.SummaryOpening + " Test pictures.",
			"structure":       map[string]any{"type": "feature-tour", "note": "held pictures", "at": []any{first, last}},
			"hook":            map[string]any{"onScreen": "a test picture", "whyItHolds": "it moves", "at": []any{first}},
			"beats":           bs,
			"typeTreatment":   map[string]any{"description": "no type", "at": []any{first}},
			"colourAndGround": map[string]any{"description": "saturated test colours", "at": []any{first, last}},
			"endCard":         map[string]any{"present": false, "description": "no end card", "at": []any{last}},
			"borrow":          []any{map[string]any{"idea": "hold each picture", "at": []any{first}}},
			"uncertainty":     []any{},
		},
		"acts":  acts,
		"model": "claude-opus-5-5",
	}
}

// The type treatment should give the measured size of each kind of
// on-screen text, as a % of the frame.
func TestValidateWarnsWhenTheTypeTreatmentGivesNoSizeForTheText(t *testing.T) {
	e, film, p, d := preparedCuts(t) // scene 2 shows BLUE
	const path = "breakdown.typeTreatment.description"
	tt := d["breakdown"].(map[string]any)["typeTreatment"].(map[string]any)

	tt["description"] = "BLUE in heavy white capitals"
	wantWarning(t, warningsAt(t, e, film, p, d, path), "%", "look", "cap height")

	tt["description"] = "BLUE in heavy white capitals, cap height 12 % of the frame's height"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("one size for one line of text: warnings %+v, want none", ws)
	}

	beatAt(d, 2)["onScreenText"] = "BARS; acme.dev"
	wantWarning(t, warningsAt(t, e, film, p, d, path), "1 size", "3 distinct")

	tt["description"] = "BLUE and BARS in capitals at 12 % and 8 %, the URL in lower case at 3 %"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("three sizes for three lines: warnings %+v, want none", ws)
	}

	// A film with no text needs no sizes.
	for i := range beats(d) {
		beatAt(d, i)["onScreenText"] = nil
	}
	tt["description"] = "no type"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("no text on screen: warnings %+v, want none", ws)
	}
}

// A film whose last picture holds still for a second or more likely ends on
// an end card.
func TestValidateWarnsWhenAHeldLastPictureIsNotAnEndCard(t *testing.T) {
	const path = "breakdown.endCard.present"
	e, film, p, d := preparedCuts(t) // ends on still bars, 4-6 s
	wantWarning(t, warningsAt(t, e, film, p, d, path), "still", "4.000", "6.000", "end card")

	ec := d["breakdown"].(map[string]any)["endCard"].(map[string]any)
	ec["present"] = true
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("present: warnings %+v, want none", ws)
	}

	// FilmRadial ends moving: no warning.
	film = testkit.FilmRadial.Path(t)
	p = prepare(t, e, film)
	if ws := warningsAt(t, e, film, p, sceneDraft(t, p, nil, nil), path); len(ws) != 0 {
		t.Errorf("a film ending in motion: warnings %+v, want none", ws)
	}
}

// A scene change whose kind is uncertain (under 0.6) must not be described
// as a sure kind of transition.
func TestValidateWarnsWhenAnUncertainSceneChangeIsDescribedAsSure(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmRadial.Path(t)
	p := prepare(t, e, film)
	tr := p.Scenes[1].Transition
	if tr == nil || tr.Confidence >= 0.6 {
		t.Fatalf("scene 2 comes in by %+v; the test needs an uncertain kind", tr)
	}
	d := sceneDraft(t, p, nil, nil)
	const path = "breakdown.beats[1].shot"

	beatAt(d, 1)["shot"] = "A wipe brings in the moving pattern."
	wantWarning(t, warningsAt(t, e, film, p, d, path), "uncertain", "0.6", "uncertainty")

	beatAt(d, 1)["shot"] = "The moving pattern comes in by an uncertain wipe."
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("said uncertain: warnings %+v, want none", ws)
	}

	beatAt(d, 1)["shot"] = "A wipe brings in the moving pattern."
	d["breakdown"].(map[string]any)["uncertainty"] = []any{"The change into scene 2 at 2.6-3.0 s is no clear kind."}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("with an uncertainty entry: warnings %+v, want none", ws)
	}
}

// fetched runs frames on one scene (or a stretch of it) and returns the
// seconds of its stills.
func fetched(t *testing.T, e *testkit.Env, film string, scene int, args ...string) []float64 {
	t.Helper()
	out := testkit.JSON[framesOut](e, append([]string{"frames", film, fmt.Sprint(scene)}, args...)...)
	var secs []float64
	for _, s := range out.Frames {
		secs = append(secs, s.Seconds)
	}
	return secs
}

// An onset dated at the earliest still a field cites ("from X s", "appears
// at X s", "by X s") while an uncited still earlier in the same scene
// exists may be late: the warning suggests "between a and X".
func TestValidateWarnsWhenAnOnsetIsDatedAtTheFirstStillCitedWithAnEarlierOneUncited(t *testing.T) {
	e, film, p, d := preparedCuts(t) // blue 2-4 s
	stills := fetched(t, e, film, 2) // about a quarter second apart from 2.000
	if len(stills) < 7 || stills[0] != 2 || stills[4] != 3 {
		t.Fatalf("scene 2's stills %v, want about quarter seconds from 2.000, 3.000 the fifth", stills)
	}
	a, x, y := fmt.Sprintf("%.3f", stills[3]), "3.000", fmt.Sprintf("%.3f", stills[6])
	const path = "breakdown.beats[1].shot"
	for _, shot := range []string{
		"The blue is on screen from 3.000 s.",
		"The blue appears at 3.000 s.",
		"By 3.000 s the frame is blue.",
	} {
		beatAt(d, 1)["shot"] = shot
		beatAt(d, 1)["at"] = []any{stills[4], stills[6]}
		wantWarning(t, warningsAt(t, e, film, p, d, path), x, a, "between "+a+" and "+x)
	}
	for _, tc := range []struct {
		shot string
		at   []any
	}{
		{"The blue is on screen between " + a + " and 3.000 s.", []any{stills[3], stills[4]}},
		{"The blue is on screen from 2.000 s.", []any{stills[0], stills[4]}},       // the scene's first still
		{"The blue holds from 3.000 to " + y + " s.", []any{stills[4], stills[6]}}, // a span, not an onset
		{"The blue is on screen from " + y + " s.", []any{stills[4], stills[6]}},   // not the earliest still cited
		{"The camera holds; the blue is still at 3.000 s.", []any{stills[4]}},      // not an onset
	} {
		beatAt(d, 1)["shot"], beatAt(d, 1)["at"] = tc.shot, tc.at
		if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
			t.Errorf("%q citing %v: warnings %+v, want none", tc.shot, tc.at, ws)
		}
	}
}

// Text in a changing stretch is quoted at its last legible state: a beat
// quoting text that cites a still in the stretch earlier than the
// stretch's last still is warned.
func TestValidateWarnsWhenChangingTextIsQuotedFromAnEarlyStill(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmTyping.Path(t) // "Control your computer" types on 2.04-3.64 s, scene 2
	p := prepare(t, e, film)
	var ch *unseenOut
	for i, c := range p.Changing {
		if slices.Contains(c.Scenes, 2) {
			ch = &p.Changing[i]
		}
	}
	if ch == nil {
		t.Fatalf("no changing stretch in scene 2: %+v", p.Changing)
	}
	stills := fetched(t, e, film, 2, "--from", fmt.Sprintf("%.3f", ch.From), "--to", fmt.Sprintf("%.3f", ch.To))
	var early float64
	for _, s := range stills {
		if s > ch.From+0.1 && s < ch.To-0.1 && early == 0 {
			early = s
		}
	}
	if early == 0 {
		t.Fatalf("no still inside the changing stretch %+v: %v", *ch, stills)
	}
	d := sceneDraft(t, p, nil, "Control your", nil)
	beatAt(d, 1)["at"] = []any{early}
	const path = "breakdown.beats[1].onScreenText"
	wantWarning(t, warningsAt(t, e, film, p, d, path), fmt.Sprintf("%.3f", early), fmt.Sprintf("%.3f", ch.To), "last legible state")

	beatAt(d, 1)["onScreenText"] = "Control your computer"
	beatAt(d, 1)["at"] = []any{early, ch.To}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("citing the stretch's last still: warnings %+v, want none", ws)
	}
	beatAt(d, 1)["onScreenText"] = nil
	beatAt(d, 1)["at"] = []any{early}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("no text quoted: warnings %+v, want none", ws)
	}
}

// A beat may cite the nearest still before its start: the still at a of a
// "between a and b" claim, where the thing is not on yet. Any earlier still
// is still outside the beat.
func TestABeatMayCiteTheNearestStillBeforeItsStart(t *testing.T) {
	e, film, p, d := preparedCuts(t) // scenes at 0, 2, 4 s
	before := -1.0
	for _, fr := range p.Frames {
		if fr.Seconds < 2-0.0005 {
			before = fr.Seconds
		}
	}
	if before <= 0 {
		t.Fatalf("no sampled frame in scene 1 after 0: %v", p.Frames)
	}
	beatAt(d, 1)["shot"] = fmt.Sprintf("The blue comes in between %.3f and 2.000 s.", before)
	beatAt(d, 1)["at"] = []any{before, 2.0}
	writeDraft(t, p, d)
	var v validateOut
	e.MustRun("validate", film).Decode(t, &v)
	if !v.Valid {
		t.Errorf("citing the nearest still before the beat: %+v, want a pass", v)
	}
	beatAt(d, 1)["at"] = []any{0.0, 2.0}
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.beats[1].at[0]", "outside this beat")
}
