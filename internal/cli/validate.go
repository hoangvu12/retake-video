package cli

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("validate", command{
		usage: "<film>",
		help:  "check the agent's draft breakdown against the rules; on a pass, complete it into the checked breakdown",
		run:   runValidate,
	})
}

// validateResult leads with the summary, then the errors, then the warnings,
// so output cut short still shows the errors.
type validateResult struct {
	Valid bool `json:"valid"`
	// Summary is one line: valid or not, how many errors and warnings.
	Summary string       `json:"summary"`
	Errors  []bd.Problem `json:"errors"`
	// Warnings are likely problems that don't fail the draft.
	Warnings []bd.Problem `json:"warnings"`
	Draft    string       `json:"draft"`
	Checked  string       `json:"checked,omitempty"` // the checked breakdown, on a pass
	Error    string       `json:"error,omitempty"`   // every problem as text, on a failure
	Next     []string     `json:"next"`
}

// validateSummary is validate's first line.
func validateSummary(draftPath string, errs, warnings int) string {
	verdict := "is valid"
	if errs > 0 {
		verdict = "is not valid"
	}
	return fmt.Sprintf("%s %s: %s, %s", filepath.Base(draftPath), verdict, plural(errs, "error"), plural(warnings, "warning"))
}

func runValidate(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("validate takes one film")
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return nil, err
	}
	ms, err := measured(film)
	if err != nil {
		return nil, err
	}
	draftPath := film.Path(bd.DraftFile)
	raw, err := os.ReadFile(draftPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no draft breakdown at %s: write it as %s describes, then validate again", draftPath, film.Path(bd.TaskFile))
	}
	if err != nil {
		return nil, err
	}
	checked := film.Path(bd.CheckedFile)
	q := bd.NextSteps(filmArg(film), draftPath, 0, nil)

	draft, problems := bd.Validate(raw, ms.rules)
	warnings := bd.Warnings(draft, ms.rules)
	if len(problems) == 0 || problems[0].Path != "draft" {
		w, err := uncheckedClaims(film, ms)
		if err != nil {
			return nil, err
		}
		if w != nil {
			warnings = append(warnings, *w)
		}
	}
	summary := validateSummary(draftPath, len(problems), len(warnings))
	// The summary first, then the errors, then the warnings.
	c.Note("%s", summary)
	for _, p := range problems {
		c.Note("error: %s", p)
	}
	for _, w := range warnings {
		c.Note("warning: %s", w)
	}
	if len(problems) > 0 {
		// A checked breakdown from an earlier draft no longer stands: removed,
		// and said so.
		next := []string{"Fix every problem in " + draftPath + ", then run: retake-video validate " + quoteArg(filmArg(film))}
		err := os.Remove(checked)
		switch {
		case err == nil:
			removed := fmt.Sprintf("%s from the last pass was removed; fix the errors and validate again", bd.CheckedFile)
			c.Note("%s", removed)
			next = append([]string{removed + "."}, next...)
		case !errors.Is(err, os.ErrNotExist):
			return nil, err
		}
		lines := make([]string, len(problems))
		for i, p := range problems {
			lines[i] = "  " + p.String()
		}
		msg := fmt.Sprintf("%s has %s:\n%s", draftPath, plural(len(problems), "problem"), strings.Join(lines, "\n"))
		return validateResult{Summary: summary, Draft: draftPath, Errors: problems, Warnings: warnings, Error: msg, Next: next},
			fmt.Errorf("%s (listed above)", summary)
	}

	ms.parts.CreatedAt = time.Now()
	// The measured sound section (cached by analyze after the first time).
	sound, err := ms.m.Sound(film, ms.scenes)
	if err != nil {
		return nil, err
	}
	ms.parts.Sound = sound
	ms.parts.Palette = ms.m.Palette(ms.scenes)
	if err := store.WriteJSON(checked, bd.Finalize(draft, ms.parts)); err != nil {
		return nil, err
	}
	c.Note("%s passed; the checked breakdown is %s", draftPath, checked)
	return validateResult{Valid: true, Summary: summary, Draft: draftPath, Checked: checked, Errors: []bd.Problem{}, Warnings: warnings, Next: q[len(q)-1:]}, nil
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, " \t&()'") {
		return `"` + s + `"`
	}
	return s
}

// filmMeasures is what validate checks a draft against and completes it
// with.
type filmMeasures struct {
	rules  bd.Rules
	parts  bd.Measured
	m      *analyze.Measure
	scenes []analyze.Scene
}

// measured reads the film's measurements and the frames prepared for it.
// The film must have been prepared with `breakdown` for this version of its
// source.
func measured(film store.Film) (filmMeasures, error) {
	rec, ok, err := bd.ReadSampled(film)
	if err != nil {
		return filmMeasures{}, err
	}
	if !ok {
		return filmMeasures{}, fmt.Errorf("%s has not been prepared (or its source changed since): run retake-video breakdown %s first, then write the draft",
			film.Title, quoteArg(filmArg(film)))
	}
	m, _, err := analyze.Load(film)
	if err != nil {
		return filmMeasures{}, err
	}
	scenes := m.Scenes()
	dur := round(m.Duration(), 3)
	requested, err := film.RequestedFrames()
	if err != nil {
		return filmMeasures{}, err
	}
	fm := filmMeasures{
		m: m, scenes: scenes,
		rules: bd.Rules{Duration: dur, Scenes: len(scenes), Opening: bd.Opening(m.Duration(), m.Info.Width, m.Info.Height, len(scenes))},
		parts: bd.Measured{
			Key: bd.Key{Kind: film.Kind, ID: film.ID}, Title: film.Title,
			URL: optional(film.URL), SourceURL: optional(film.SourceURL),
			Video:     bd.Video{URL: film.Video, Role: "analysis", DurationSeconds: dur},
			Unseen:    rec.Unseen,
			Sampled:   absFrames(film, rec.Frames),
			Requested: absFrames(film, requested),
		},
	}
	fm.rules.Changing = rec.Changing
	fm.rules.Arrivals = filmArrivals(film, m, scenes)
	fm.rules.Frame = 1 / m.SourceFPS()
	fm.rules.Film = filmArg(film)
	fm.rules.Sampled = []float64{}
	for _, fr := range rec.Frames {
		fm.rules.Sampled = append(fm.rules.Sampled, fr.Seconds)
	}
	for _, fr := range append(append([]store.SeenFrame{}, rec.Frames...), requested...) {
		fm.rules.Frames = append(fm.rules.Frames, fr.Seconds)
	}
	for _, c := range m.TitleCards(scenes) {
		fm.rules.TitleCards = append(fm.rules.TitleCards, c.Start)
	}
	fm.rules.EndCard = endCandidate(m, scenes, rec.Frames)
	looks, err := film.Looks()
	if err != nil {
		return filmMeasures{}, err
	}
	for _, im := range looks {
		if strings.Contains(path.Base(im.Path), "_crop-") {
			fm.rules.Crops = append(fm.rules.Crops, im.Seconds)
		}
	}
	for _, s := range scenes[min(1, len(scenes)):] {
		fm.rules.SceneChanges = append(fm.rules.SceneChanges, bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith,
			Transition: &bd.Transition{Kind: s.Kind, From: s.From, To: s.To, Confidence: round(s.Confidence, 2), Evidence: s.Evidence, Still: s.Still}})
	}
	return fm, nil
}

// endCandidate is the film's end-card candidate (see analyze.EndCard), with
// the sampled frame nearest its middle among frames inside it as its still;
// nil when there is none.
func endCandidate(m *analyze.Measure, scenes []analyze.Scene, frames []store.SeenFrame) *bd.EndCandidate {
	k, ok := m.EndCard(scenes)
	if !ok {
		return nil
	}
	from, to := k.From, k.To
	out := &bd.EndCandidate{From: from, To: to, ScaleIn: k.ScaleIn}
	mid := (from + to) / 2
	for _, f := range frames {
		if f.Seconds >= from && f.Seconds < to && (out.Still == 0 || math.Abs(f.Seconds-mid) < math.Abs(out.Still-mid)) {
			out.Still = f.Seconds
		}
		out.StartSampled = out.StartSampled || math.Abs(f.Seconds-from) < bd.EdgeTolerance
	}
	return out
}

// checkedBreakdown returns the film's checked breakdown while it still
// stands: written after the current draft and the current sampling, of the
// current source. stale is true when a checked file exists but no longer
// stands.
func checkedBreakdown(film store.Film) (c *bd.Checked, stale bool, err error) {
	path := film.Path(bd.CheckedFile)
	st, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	for _, dep := range []string{bd.DraftFile, bd.SampledFile} {
		ds, err := os.Stat(film.Path(dep))
		if err != nil || ds.ModTime().After(st.ModTime()) {
			return nil, true, nil
		}
	}
	if _, ok, err := bd.ReadSampled(film); err != nil || !ok {
		return nil, true, err
	}
	var out bd.Checked
	if err := store.ReadJSON(path, &out); err != nil {
		return nil, true, nil
	}
	return &out, false, nil
}
