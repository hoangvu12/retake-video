package e2e

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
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
			"typeTreatment":   map[string]any{"description": "white capitals, cap height 12 % of the frame's height", "at": []any{first}},
			"colourAndGround": map[string]any{"description": "saturated test colours", "at": []any{first, last}},
			"endCard":         noEndCard(p, "no end card", last),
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

	// No size at all is an error.
	tt["description"] = "BLUE in heavy white capitals, spanning 20–80 % of the width"
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), path, "no size", "look", "cap height")

	tt["description"] = "BLUE in heavy white capitals, cap height 12 % of the frame's height"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("one size for one line of text: warnings %+v, want none", ws)
	}

	// A size for the main text of each kind, not each string: many interface
	// strings need one interface size.
	beatAt(d, 1)["shot"] = "A title card: the headline BLUE on a plain ground."
	beatAt(d, 2)["shot"] = "A phone mock-up shows a chat: the 'Hey' bubble arrives, then a typed reply."
	beatAt(d, 2)["onScreenText"] = "Hey; Want to meet?; Send; Search; Settings; Done; Inbox; 9:41"
	tt["description"] = "The headline BLUE is heavy white capitals, cap height 12 %."
	wantWarning(t, warningsAt(t, e, film, p, d, path), "interface", `"Hey"`, "look")
	tt["description"] = "The headline BLUE is heavy white capitals, cap height 12 %. Interface text in the phone is a small sans."
	wantWarning(t, warningsAt(t, e, film, p, d, path), "interface", `"Hey"`)

	// A size in a sentence naming the kind clears it; so does one whose
	// sentence carries on from the sentence naming it.
	for _, desc := range []string{
		"The headline BLUE is heavy white capitals, cap height 12 %. In the phone, the chat bubble 'Hey' is 2.1 % from ascender to baseline.",
		"The headline BLUE is heavy white capitals, cap height 12 %. Text in the phone is a small grey sans. Its 'Hey' bubble measures 2.1 %, ascender to baseline.",
	} {
		tt["description"] = desc
		if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
			t.Errorf("%q: warnings %+v, want none", desc, ws)
		}
	}
	// A size for a line of one kind doesn't size another kind, and a kind
	// word inside a quote names no kind.
	beatAt(d, 1)["onScreenText"] = "BLUE; ARCHETYPE"
	beatAt(d, 1)["shot"] = "A title card: the headline BLUE. The poster 'ARCHETYPE' is pinned beside it."
	tt["description"] = "The headline BLUE is heavy white capitals, cap height 12 %. In the phone, the chat bubble 'Hey' is 2.1 %. The word 'poster' there is a serif 8.1 % tall."
	wantWarning(t, warningsAt(t, e, film, p, d, path), "poster", `"ARCHETYPE"`)
	tt["description"] = "The headline BLUE is heavy white capitals, cap height 12 %. In the phone, the chat bubble 'Hey' is 2.1 %. The poster title 'ARCHETYPE' is a serif 8.1 % tall."
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("every kind sized: warnings %+v, want none", ws)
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

// An onset ("from X s", "appears at X s", "arrives at X s", "by X s")
// dated at the first still a field cites in its scene, while the still
// just before X in that scene goes uncited, is an error: the thing may
// already show there. "between a and X" brackets it.
func TestValidateFailsAnOnsetDatedAfterAnUncitedEarlierStill(t *testing.T) {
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
		"The blue arrives at 3.000 s.",
		"The blue appears again, at 3.000 s.",
		"By 3.000 s the frame is blue.",
		"The blue is complete at 3.000 s.",
		"The bars are finished at 3.000 s.",
	} {
		beatAt(d, 1)["shot"] = shot
		beatAt(d, 1)["at"] = []any{stills[4], stills[6]}
		writeDraft(t, p, d)
		wantProblem(t, invalid(t, e, film), path, x, a, "between "+a+" and "+x)
	}
	for _, tc := range []struct {
		shot string
		at   []any
	}{
		{"The blue is on screen between " + a + " and 3.000 s.", []any{stills[3], stills[4]}},
		{"The blue is on screen from 2.000 s.", []any{stills[0], stills[4]}},                         // the scene's first still
		{"The blue holds from 3.000 to " + y + " s.", []any{stills[4], stills[6]}},                   // a span, not an onset
		{"The blue holds from 3.000 s to the end of the scene.", []any{stills[4], stills[6]}},        // a span
		{"The blue is on screen from " + y + " s.", []any{stills[2], stills[4], stills[6]}},          // earlier stills of the scene cited
		{"The camera holds; the blue is still at 3.000 s.", []any{stills[4]}},                        // not an onset
		{"No pattern is on screen at 3.000 s.", []any{stills[4]}},                                    // an absence
		{"The sound measures a silence from 3.000 s.", []any{stills[4]}},                             // a measured time
		{"By 3.000 s the frame is blue, as at " + a + " s.", []any{stills[2], stills[3], stills[4]}}, // a still 0.25 s before
	} {
		beatAt(d, 1)["shot"], beatAt(d, 1)["at"] = tc.shot, tc.at
		writeDraft(t, p, d)
		var v validateOut
		e.Run("validate", film).Decode(t, &v)
		if hasProblem(v.Errors, path) {
			t.Errorf("%q citing %v: errors %+v, want none at %s", tc.shot, tc.at, v.Errors, path)
		}
	}
}

// "by t" says the thing is there at t. Unbracketed (no earlier still of
// the scene cited while one exists) it is an error, as any onset (see
// TestValidateFailsAnOnsetDatedAfterAnUncitedEarlierStill). Bracketed only
// loosely, by an earlier cited still but none in the 0.5 s before t, it is
// a warning saying to fetch one. A "by t" within 0.5 s of its scene's
// start needs none.
func TestValidateWarnsOnAByBracketedOnlyLoosely(t *testing.T) {
	e, film, p, d := preparedCuts(t) // blue 2-4 s
	stills := fetched(t, e, film, 2) // quarter seconds from 2.000
	const path = "breakdown.beats[1].shot"
	// Cites the scene's first still and 3.000 s: 1 s apart.
	beatAt(d, 1)["shot"] = "At 2.000 s the frame is blue; by 3.000 s it is still blue."
	beatAt(d, 1)["at"] = []any{stills[0], stills[4]}
	wantWarning(t, warningsAt(t, e, film, p, d, path), "by 3.000 s", "0.5 s", "frames", "--from 2.500 --to 3.000", "between a and 3.000 s")

	beatAt(d, 1)["at"] = []any{stills[0], stills[3], stills[4]} // 2.750 is within 0.5 s
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("a cited still 0.25 s before: warnings %+v, want none", ws)
	}
	beatAt(d, 1)["shot"] = "By 2.250 s the frame is blue."
	beatAt(d, 1)["at"] = []any{stills[0], stills[1]}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("by a time 0.25 s into the scene: warnings %+v, want none", ws)
	}
}

func validateRun(t *testing.T, e *testkit.Env, film string) validateOut {
	t.Helper()
	var v validateOut
	e.Run("validate", film).Decode(t, &v)
	return v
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
	// The later still cited by another part of the draft: the run has
	// looked at it.
	beatAt(d, 1)["at"] = []any{early}
	d["breakdown"].(map[string]any)["typeTreatment"].(map[string]any)["at"] = []any{ch.To}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("the later still cited in the type treatment: warnings %+v, want none", ws)
	}
	d["breakdown"].(map[string]any)["typeTreatment"].(map[string]any)["at"] = []any{p.Frames[0].Seconds}
	// A cited still of the scene after the stretch shows a later state.
	var after float64
	for _, fr := range p.Frames {
		if fr.Seconds > ch.To+0.01 && fr.Seconds < p.Scenes[1].End-0.01 && after == 0 {
			after = fr.Seconds
		}
	}
	if after > 0 {
		beatAt(d, 1)["at"] = []any{early, after}
		if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
			t.Errorf("citing a still after the stretch: warnings %+v, want none", ws)
		}
	}
	beatAt(d, 1)["onScreenText"] = nil
	beatAt(d, 1)["at"] = []any{early}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("no text quoted: warnings %+v, want none", ws)
	}
}

// A changing stretch that runs to the next beat's start: its last still is
// the next beat's first. Cited there, it is seen; and the earlier beat may
// cite it too (the edge still) for its text's last state.
func TestTheEdgeStillAnswersTheChangingTextWarning(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmTyping.Path(t) // types on 2.04-3.64 s, scene 2 (2-4.5 s)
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
	early := stills[len(stills)/2]
	// Split scene 2 at the stretch's last still: beat 1 ends there, beat 2
	// starts there.
	d := sceneDraft(t, p, nil, "Control your", nil)
	bs := beats(d)
	second := map[string]any{"startSeconds": ch.To, "endSeconds": p.Scenes[1].End, "purpose": "proof",
		"shot": "the title holds", "onScreenText": "Control your computer", "at": []any{ch.To}}
	beatAt(d, 1)["endSeconds"] = ch.To
	beatAt(d, 1)["at"] = []any{early}
	d["breakdown"].(map[string]any)["beats"] = append(bs[:2:2], append([]any{second}, bs[2:]...)...)
	const path = "breakdown.beats[1].onScreenText"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("the stretch's last still cited by the next beat: warnings %+v, want none", ws)
	}
	// The next beat cites another still: the edge one is cited nowhere.
	var later float64
	for _, fr := range p.Frames {
		if fr.Seconds > ch.To+0.01 && fr.Seconds < p.Scenes[1].End {
			later = fr.Seconds
		}
	}
	if later == 0 {
		t.Skip("no sampled frame in scene 2 after the stretch")
	}
	beatAt(d, 2)["at"] = []any{later}
	beatAt(d, 1)["at"] = []any{early}
	ws := warningsAt(t, e, film, p, d, path)
	wantWarning(t, ws, fmt.Sprintf("%.3f", ch.To), "next beat's first still")
	// The earlier beat may cite the edge still itself.
	beatAt(d, 1)["at"] = []any{early, ch.To}
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("the edge still cited by the earlier beat: warnings %+v, want none", ws)
	}
}

// An uncertainty entry parking text as not transcribed is warned: small
// text a cited still shows is read with a look crop and quoted.
func TestValidateWarnsOnTextParkedAsNotTranscribed(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	for i, u := range []string{
		"The small body copy is not transcribed.",
		"The footer is too small to read.",
		"The card's second line was not quoted.",
		"Small interface text in the windows is left out of the quoted texts; only the main texts are quoted.",
		"The spelling of the third row is unsettled, so the row is left out of the quoted text.",
		"Paragraph copy inside the mockups is treated as texture.",
		"The sidebar labels were not read.",
		"The legal line under the logo is omitted.",
		"The labels are too small to make out at this size.",
	} {
		d["breakdown"].(map[string]any)["uncertainty"] = []any{"The cut at 2.000 s may be a fade.", u}
		wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.uncertainty[1]"), "look", "--crop", "quote")
		if ws := warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"); len(ws) != 0 {
			t.Errorf("%d: an entry parking no text: warnings %+v, want none", i, ws)
		}
	}
	// Text that really can't be read, named with a look crop's still, stays;
	// and "left out" about something other than text is no parked text.
	cited := fmt.Sprintf("%.3f", p.Frames[0].Seconds)
	e.MustRun("look", film, cited, "--crop", "10,70,80,25")
	for _, u := range []string{
		"The footer is illegible on the look crop at " + cited + " s.",
		"The caption is too blurred to read at " + cited + " s, even cropped.",
		"The push-in the camera table lists is left out of the draft: look could not size the subject.",
	} {
		d["breakdown"].(map[string]any)["uncertainty"] = []any{u}
		if ws := warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"); len(ws) != 0 {
			t.Errorf("%q: warnings %+v, want none", u, ws)
		}
	}
	d["breakdown"].(map[string]any)["uncertainty"] = []any{"The footer is illegible."}
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"), "look")
	// "Too <adjective> [and <adjective>] to read" parks text in every form:
	// size is no reason to leave text out, even with a crop cited; only text
	// called blurred or illegible on a look crop stays.
	plain := fmt.Sprintf("%.3f", p.Frames[1].Seconds)
	for u, warn := range map[string]bool{
		"The French body paragraphs are too small and blurred to read in the look crop at " + cited + " s.": true,
		"The body text is too small to read in the look crop at " + cited + " s.":                           true,
		"The footer is too small and blurred to read.":                                                      true,
		"The caption is too faint and soft to make out at " + plain + " s.":                                 true,
		"The caption is too blurred to read at " + plain + " s.":                                            true,
		"The page's body copy is unreadable.":                                                               true,
		"The page's body copy is unreadable on the look crop at " + cited + " s.":                           false,
		"The caption is too blurry to make out on the look crop at " + cited + " s.":                        false,
	} {
		d["breakdown"].(map[string]any)["uncertainty"] = []any{u}
		ws := warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]")
		if warn && len(ws) != 1 || !warn && len(ws) != 0 {
			t.Errorf("%q: warnings %+v, want a warning: %v", u, ws, warn)
		}
	}
	d["breakdown"].(map[string]any)["uncertainty"] = []any{}
	// In a beat or the type treatment too.
	beatAt(d, 1)["shot"] = "A blue field; its small label text is left out."
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.beats[1].shot"), "left out", "look")
	beatAt(d, 1)["shot"] = "A blue field."
	d["breakdown"].(map[string]any)["typeTreatment"].(map[string]any)["description"] = "White capitals, cap height 12 % of the frame's height. Smaller label text is not quoted."
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.typeTreatment.description"), "not quoted", "look")
}

// Text left out is caught by what a sentence means, not by a list of
// phrases: any sentence saying text, wording, digits or labels were not
// quoted, read, transcribed, given, claimed or listed parks it, unless the
// same entry cites a look crop and calls the text illegible, blurred or cut
// off.
func TestValidateWarnsOnTextLeftOutByMeaning(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	b := d["breakdown"].(map[string]any)
	for _, u := range []string{
		"The minutes countdown on the flight pill ('Arrives in ... m') changes, and its digits are not read here.",
		"No claim is made about the wording of the paragraph lines on the book and paper cards.",
		"The sidebar chat list, Finder title and small Slack names and times were read at reduced size and are not all quoted.",
		"The card labels are not given.",
		"The names in the list aren't listed one by one.",
		"Body copy was never transcribed.",
		"The numbers on the dial weren't read.",
		"No attempt was made to read the small print.",
		"Its wording is not claimed.",
	} {
		b["uncertainty"] = []any{u}
		wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"), "look", "--crop", "quote")
	}
	for _, u := range []string{
		"The headline does not read as a zoom: the camera holds.",
		"No camera move is claimed at 3.000 s.",
		"The cut at 2.000 s is not given a kind by the table beyond cut.",
		"The title's colour is not given in the palette.",
		// About a camera move, the size rule's descenders, or which thing a
		// text names: no text is left out.
		"No layer or tilt is claimed under the title text: the table's rows are taken as measured.",
		"The type size is the title line's height in the look crop, descenders left out.",
		"It is uncertain whether the truck at 2.000 s is the one the callout's label names (not claimed).",
		"Whether the card is the same one the caption names is not claimed.",
	} {
		b["uncertainty"] = []any{u}
		if ws := warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"); len(ws) != 0 {
			t.Errorf("%q: warnings %+v, want none", u, ws)
		}
	}
	// Called illegible, blurred or cut off on a look crop's still: it stays.
	// On a still with no look crop, or with no such word, it is parked.
	plain := fmt.Sprintf("%.3f", p.Frames[1].Seconds)
	crop := fmt.Sprintf("%.3f", p.Frames[0].Seconds)
	e.MustRun("look", film, crop, "--crop", "0,60,100,40")
	for u, want := range map[string]bool{
		"The footer's digits are not read: they are blurred on the look crop at " + crop + " s.":     false,
		"The edge label is cut off by the frame on the crop at " + crop + " s, so it is not quoted.": false,
		"The search bar's text could not be read after " + crop + " s, as the picture had faded.":    false,
		"The footer's digits are not read: they are blurred at " + plain + " s.":                     true,
		"The footer's digits are not read; the crop at " + crop + " s shows them.":                   true,
	} {
		b["uncertainty"] = []any{u}
		if ws := warningsAt(t, e, film, p, d, "breakdown.uncertainty[0]"); (len(ws) == 1) != want {
			t.Errorf("%q: warnings %+v, want a warning: %v", u, ws, want)
		}
	}
	b["uncertainty"] = []any{}
	// A beat citing the crop's still may say its text is cut off there.
	beatAt(d, 0)["shot"] = "A moving pattern; a label at its edge is cut off, so its text is not quoted."
	if ws := warningsAt(t, e, film, p, d, "breakdown.beats[0].shot"); len(ws) != 0 {
		t.Errorf("a beat citing the look crop's still: warnings %+v, want none", ws)
	}
	beatAt(d, 1)["shot"] = "A blue field; a label at its edge is cut off, so its text is not quoted."
	wantWarning(t, warningsAt(t, e, film, p, d, "breakdown.beats[1].shot"), "look")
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

	// Stills fetched between it and the start don't push the sampled one out:
	// any still from the last sampled or cited one before the start is
	// citable. An earlier fetched still is not.
	var from float64
	for _, fr := range p.Frames {
		if fr.Seconds < before-0.0005 {
			from = fr.Seconds
		}
	}
	stills := fetched(t, e, film, 1, "--from", fmt.Sprintf("%.3f", from), "--to", "2.000")
	var between, earlier []float64
	for _, s := range stills {
		switch {
		case s > before+0.0005 && s < 2-0.0005:
			between = append(between, s)
		case s > from+0.0005 && s < before-0.0005:
			earlier = append(earlier, s)
		}
	}
	if len(between) == 0 || len(earlier) == 0 {
		t.Fatalf("stills %v: want some between %.3f and 2.000 and some between %.3f and %.3f", stills, before, from, before)
	}
	for _, at := range [][]any{{before, 2.0}, {between[0], 2.0}, {before, between[len(between)-1], 2.0}} {
		beatAt(d, 1)["at"] = at
		writeDraft(t, p, d)
		if v := validateRun(t, e, film); !v.Valid {
			t.Errorf("citing %v with stills fetched before the start: %+v, want a pass", at, v)
		}
	}
	beatAt(d, 1)["at"] = []any{earlier[len(earlier)-1], 2.0}
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.beats[1].at[0]", "outside this beat")
	// A fetched still cited by another part of the draft is the last cited
	// one before the start: the sampled one before it is outside the beat.
	d["breakdown"].(map[string]any)["typeTreatment"].(map[string]any)["at"] = []any{between[0]}
	beatAt(d, 1)["at"] = []any{before, 2.0}
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), "breakdown.beats[1].at[0]", "outside this beat")
}

// A state that begins at its scene's start (within a frame) needs no earlier
// still, even where the start, written to 3 decimals, falls a hair before
// the measured one (2.333 for 2.3333); a later onset is bracketed by a still
// of its own scene, which the message names.
func TestAnOnsetAtASceneStartNeedsNoEarlierStill(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmEdgeCut // 24 fps, cut to blue at 2.3333 s
	film := f.Path(t)
	p := prepare(t, e, film)
	if len(p.Scenes) != 2 || !near(p.Scenes[1].Start, 56.0/24, 0.001) {
		t.Fatalf("scenes %+v, want a cut at 2.333", p.Scenes)
	}
	every := fetched(t, e, film, 2, "--from", "2.333", "--to", "2.700", "--step", strconv.FormatFloat(f.Frame(), 'f', -1, 64))
	if len(every) < 6 {
		t.Fatalf("scene 2's first stills %v, want every frame", every)
	}
	d := sceneDraft(t, p, nil, nil)
	const path = "breakdown.beats[1].shot"
	for _, x := range every[:2] { // the scene's first frame, and one frame on
		for _, shot := range []string{"The frame is blue from %.3f s.", "The blue is complete at %.3f s.", "The frame is blue by %.3f s."} {
			s := fmt.Sprintf(shot, x)
			beatAt(d, 1)["shot"], beatAt(d, 1)["at"] = s, []any{x}
			writeDraft(t, p, d)
			var v warnedOut
			e.Run("validate", film).Decode(t, &v)
			if hasProblem(v.Errors, path) || hasProblem(v.Warnings, path) {
				t.Errorf("%q: errors %+v, warnings %+v, want none at %s", s, v.Errors, v.Warnings, path)
			}
		}
	}
	x := every[5]
	beatAt(d, 1)["shot"], beatAt(d, 1)["at"] = fmt.Sprintf("The blue is complete at %.3f s.", x), []any{x}
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), path, fmt.Sprintf("%.3f", every[4]), "scene 2")
}

// "fills", "covers", "takes up" or "spans" with a share of the frame ("the
// left half", "most of the frame") and no measured % is an unmeasured size:
// a warning to measure it with look or soften the word.
func TestValidateWarnsOnAnUnmeasuredSizeWord(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	const path = "breakdown.beats[1].shot"
	for _, shot := range []string{
		"The blue fills the left half of the frame.",
		"The blue card covers most of the frame.",
		"It takes up two thirds of the height.",
		"The bars span most of the width.",
		// "fills" or "covers" with a region of the frame, too.
		"The card fills the frame's centre-right.",
		"A photo covers the left side.",
		"The headline fills the upper part of the frame.",
		"The phone covers the bottom corner.",
	} {
		beatAt(d, 1)["shot"] = shot
		wantWarning(t, warningsAt(t, e, film, p, d, path), "look", "%")
	}
	for _, shot := range []string{
		"The blue fills the left half of the frame, 0–50 % of the width.",
		"The card fills the frame's centre-right, 52–96 % of the width.",
		"The blue fills the frame.",
		"The rocket fills the whole frame.",
		"Three magazine covers slide in.",
		"The blue holds for half a second.",
		"A white flash fills the frame for half a second.",
		"The ground fills with violet from the left.",
		"A magenta magazine cover enters from the right edge.",
		"Three covers slide in from the left.",
		"The headline sits at the top; a photo covers it.",
	} {
		beatAt(d, 1)["shot"] = shot
		if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
			t.Errorf("%q: warnings %+v, want none", shot, ws)
		}
	}
}

// A quote marked unfinished ("never completes", "(typing)", "unfinished",
// "cut off mid-word") fails unless its beat cites a still within 0.2 s
// before the text goes: the end of its scene at a cut, or the start of a
// dissolve or fade out of it. The error names that last still's time and
// the frames command that fetches it, and claims.md lists the last still
// under the quote, so the checker reads its final state.
func TestAHalfTypedQuoteCitesTheLastStillBeforeItsTextGoes(t *testing.T) {
	e, film, p, d := preparedCuts(t) // blue 2-4 s, then a cut to bars
	const path = "breakdown.beats[1].onScreenText"
	q := filepath.ToSlash(film)
	for _, text := range []string{"BLU (never completes)", "BLU (typing)", "BLU, unfinished", "BLU (cut off mid-word)"} {
		beatAt(d, 1)["onScreenText"] = text
		writeDraft(t, p, d)
		wantProblem(t, invalid(t, e, film), path, "3.960", "retake-video frames "+q+" 2 --from 3.800 --to 3.960 --step 0.04")
	}
	// Quoted as typed, or with the final state cited, it stands.
	beatAt(d, 1)["onScreenText"] = "BLUE"
	writeDraft(t, p, d)
	if v := testkit.JSON[validateOut](e, "validate", film); !v.Valid {
		t.Errorf("a quote not marked unfinished: %+v, want a pass", v)
	}
	fetched(t, e, film, 2, "--from", "3.800", "--to", "3.960", "--step", "0.04")
	beatAt(d, 1)["onScreenText"] = "BLU (never completes)"
	beatAt(d, 1)["at"] = append(beatAt(d, 1)["at"].([]any), 3.96)
	writeDraft(t, p, d)
	if v := testkit.JSON[validateOut](e, "validate", film); !v.Valid {
		t.Errorf("the last still before the cut cited: %+v, want a pass", v)
	}
	_, md := claimsMD(t, e, film)
	lines := strings.Split(md, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "BLU (never completes)"`) })
	if at < 0 || !strings.Contains(lines[at+1], "3.960 s") || !strings.Contains(lines[at+1], "0003.960.jpg") || !strings.Contains(lines[at+1], "final") {
		t.Errorf("under the unfinished quote, want its last still (3.960 s) for its final state:\n%s\n%s", lines[at], lines[at+1])
	}
}

// The error for an unfinished quote at a cut names only stills on disk:
// those of the span its final state lies in, else none yet and the frames
// command that fetches them. A beat ending inside its scene may cite the
// still at its own end (the edge rule) for that state. Text cut off by the
// frame's edge is no unfinished quote.
func TestAnUnfinishedQuotesErrorNamesOnlyStillsOnDisk(t *testing.T) {
	e, film, p, d := preparedCuts(t) // blue 2-4 s, then a cut to bars, 25 fps
	const path = "breakdown.beats[1].onScreenText"
	q := filepath.ToSlash(film)
	beatAt(d, 1)["onScreenText"] = "BLU (cut off at the frame edge)"
	writeDraft(t, p, d)
	if v := testkit.JSON[validateOut](e, "validate", film); !v.Valid {
		t.Errorf("text cut off by the frame edge: %+v, want a pass", v)
	}
	beatAt(d, 1)["onScreenText"] = "BLU (never completes)"
	writeDraft(t, p, d)
	wantProblem(t, invalid(t, e, film), path, "none yet", "retake-video frames "+q+" 2 --from 3.800 --to 3.960 --step 0.04")
	fetched(t, e, film, 2, "--from", "3.800", "--to", "3.960", "--step", "0.08")
	ps := invalid(t, e, film)
	wantProblem(t, ps, path, "3.800, 3.880, 3.960 s")
	// Beat 1 ends at 3.000 s, inside its scene: the still at its end shows
	// the text's final state there.
	fetched(t, e, film, 2, "--from", "3.000", "--to", "3.010")
	beatAt(d, 1)["endSeconds"], beatAt(d, 2)["startSeconds"] = 3.0, 3.0
	beatAt(d, 2)["at"] = append([]any{3.0}, beatAt(d, 2)["at"].([]any)...)
	beatAt(d, 1)["at"] = append(beatAt(d, 1)["at"].([]any), 3.0)
	writeDraft(t, p, d)
	if hasProblem(testkit.JSON[validateOut](e, "validate", film).Errors, path) {
		t.Errorf("a beat ending at 3.000 s citing the still at its end: want no problem at %s", path)
	}
}

// Text cut off by a dissolve or fade may keep typing into it: its last state
// is on the last still where it still reads, anywhere from the change's
// start to its end. A still before the change fails; the error gives the
// span, the stills of it on disk and the frames command that fetches the
// stills through it, and asks for the fullest state they show. Any still in
// the span stands, and claims.md lists the stills through it under the
// quote.
func TestAHalfTypedQuoteBeforeADissolveCitesAStillThroughIt(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmTypingDissolve // types a letter every 0.1 s, on into a cross-fade over 3.0-3.6 s
	film := f.Path(t)
	p := prepare(t, e, film)
	if len(p.Scenes) != 2 || p.Scenes[1].Transition == nil || p.Scenes[1].Transition.Kind == "cut" {
		t.Fatalf("scenes %+v, want two, the second by a dissolve", p.Scenes)
	}
	tr := p.Scenes[1].Transition
	const path = "breakdown.beats[0].onScreenText"
	d := sceneDraft(t, p, "Everyone deserves beau (never completes)", nil)
	// The still just before the change: the text types on after it.
	before := fetched(t, e, film, 1, "--from", fmt.Sprintf("%.3f", tr.From-0.2), "--to", fmt.Sprintf("%.3f", tr.From-0.03), "--step", strconv.FormatFloat(f.Frame(), 'f', -1, 64))
	beatAt(d, 0)["at"] = []any{0.0, before[len(before)-1]}
	wantProblem(t, invalid0(t, e, film, p, d), path,
		fmt.Sprintf("%.3f", tr.From), fmt.Sprintf("%.3f", tr.To), fmt.Sprintf("%.3f", tr.Still), "fullest",
		fmt.Sprintf("retake-video frames %s 1 --from %.3f --to %.3f --step %s", filepath.ToSlash(film), tr.From, tr.To, strconv.FormatFloat(f.Frame(), 'g', 4, 64)))
	// A still inside the dissolve, while the text still reads, stands.
	through := fetched(t, e, film, 1, "--from", fmt.Sprintf("%.3f", tr.From), "--to", fmt.Sprintf("%.3f", tr.To), "--step", "0.08")
	if len(through) < 4 {
		t.Fatalf("stills through the dissolve %v, want several", through)
	}
	beatAt(d, 0)["at"] = []any{0.0, through[2]}
	writeDraft(t, p, d)
	if v := testkit.JSON[validateOut](e, "validate", film); !v.Valid {
		t.Errorf("a still inside the dissolve cited: %+v, want a pass", v)
	}
	_, md := claimsMD(t, e, film)
	lines := strings.Split(md, "\n")
	at := slices.IndexFunc(lines, func(l string) bool {
		return strings.HasSuffix(l, `on screen: "Everyone deserves beau (never completes)"`)
	})
	if at < 0 {
		t.Fatalf("no claim for the quote:\n%s", md)
	}
	un := lines[at+1]
	for _, x := range []float64{through[0], through[len(through)-1], tr.Still} {
		if !strings.Contains(un, fmt.Sprintf("%08.3f.jpg", x)) {
			t.Errorf("unfinished line %q should list the still at %.3f, through the dissolve", un, x)
		}
	}
	if !strings.Contains(un, "unfinished:") || !strings.Contains(un, "fullest") {
		t.Errorf("unfinished line %q should ask for the fullest state the stills show", un)
	}
}

// The stills a beat cites inside a dissolve or fade are marked so in
// claims.md, the change's span named, and the checker's brief lists text in
// them as unquoted only when it reads plainly and isn't quoted already: the
// fading text of a dissolve is not unquoted text.
func TestClaimsMarksTheStillsInsideADissolve(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmTypingDissolve.Path(t) // a cross-fade over 3.0-3.6 s
	p := prepare(t, e, film)
	if len(p.Scenes) != 2 || p.Scenes[1].Transition == nil || p.Scenes[1].Transition.Kind == "cut" {
		t.Fatalf("scenes %+v, want two, the second by a dissolve", p.Scenes)
	}
	tr := p.Scenes[1].Transition
	through := fetched(t, e, film, 1, "--from", fmt.Sprintf("%.3f", tr.From), "--to", fmt.Sprintf("%.3f", tr.To), "--step", "0.08")
	if len(through) < 3 {
		t.Fatalf("stills through the dissolve %v, want several", through)
	}
	d := sceneDraft(t, p, "Everyone deserves beau (never completes)", nil)
	beatAt(d, 0)["at"] = []any{0.0, through[1]}
	writeDraft(t, p, d)
	_, md := claimsMD(t, e, film)
	line := func(x float64) string {
		for _, l := range strings.Split(md, "\n") {
			if strings.HasPrefix(l, "- ") && strings.Contains(l, fmt.Sprintf("%08.3f.jpg", x)) {
				return l
			}
		}
		t.Fatalf("claims.md lists no still at %.3f:\n%s", x, md)
		return ""
	}
	span := fmt.Sprintf("inside the %s from %.3f to %.3f s", tr.Kind, tr.From, tr.To)
	if l := line(through[1]); !strings.Contains(l, span) {
		t.Errorf("the still inside the change %q should say %q", l, span)
	}
	if l := line(0); strings.Contains(l, "inside the") {
		t.Errorf("the still before the change %q is marked inside it", l)
	}
	for name, text := range map[string]string{"claims.md": md, "the task file": readTask(t, p)} {
		if !strings.Contains(text, `"inside the`) || !strings.Contains(text, "reads plainly") {
			t.Errorf("%s should tell the checker to list text from a still inside a dissolve as unquoted only when it reads plainly", name)
		}
	}
}

// invalid0 writes the draft and returns validate's problems (it must fail).
func invalid0(t *testing.T, e *testkit.Env, film string, p prepareOut, d map[string]any) []problemOut {
	t.Helper()
	writeDraft(t, p, d)
	return invalid(t, e, film)
}

// A quote of 12 words or more is warned unless its beat cites a look crop,
// read at full resolution; claims.md asks the checker to compare it word by
// word against the crop.
func TestALongQuoteIsReadFromALookCrop(t *testing.T) {
	e, film, p, d := preparedCuts(t)
	const path = "breakdown.beats[1].onScreenText"
	long := "Resistance to change is the enemy of intimate, meaningful, and lasting design work"
	beatAt(d, 1)["onScreenText"] = "BLUE; " + long
	wantWarning(t, warningsAt(t, e, film, p, d, path), "look", "--crop", "word by word")
	beatAt(d, 1)["onScreenText"] = "BLUE; Resistance to change is the enemy of intimate and meaningful design"
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("an 11-word quote: warnings %+v, want none", ws)
	}
	// Against a black ground the blue is content: a crop that holds some.
	crop := testkit.JSON[lookOut](e, "look", film, "2.000", "--crop", "10,10,80,40", "--ground", "#000000")
	beatAt(d, 1)["onScreenText"] = "BLUE; " + long
	if ws := warningsAt(t, e, film, p, d, path); len(ws) != 0 {
		t.Errorf("with a look crop cited: warnings %+v, want none", ws)
	}
	_, md := claimsMD(t, e, film)
	lines := strings.Split(md, "\n")
	at := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "`+long+`"`) })
	if at < 0 || !strings.Contains(lines[at+1], "word by word") || !strings.Contains(lines[at+1], filepath.Base(crop.Path)) {
		t.Errorf("under the long quote, want the ask to compare it word by word against %s:\n%s\n%s", crop.Path, lines[at], lines[at+1])
	}
	short := slices.IndexFunc(lines, func(l string) bool { return strings.HasSuffix(l, `on screen: "BLUE"`) })
	if strings.Contains(lines[short+1], "word by word") {
		t.Errorf("a short quote gets no word-by-word ask: %q", lines[short+1])
	}
}
