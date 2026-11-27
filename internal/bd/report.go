package bd

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/hoangvu12/retake-video/internal/analyze"
)

// ReportFile is the readable report `report` writes in the film folder.
const ReportFile = "report.md"

// Credit is a posts.design film's attribution.
type Credit struct {
	Brand        string
	AuthorName   string
	AuthorHandle string
	AuthorURL    string
	PostURL      string // the posts.design page
	SourceURL    string // the original post
}

// ReportInput is what a report needs besides the checked breakdown.
type ReportInput struct {
	// Dir is the folder the report is written in; images are linked
	// relative to it, so the folder can be moved.
	Dir string
	// Credit is set for a posts.design film.
	Credit *Credit
	// Sound is the checked breakdown's measured sound section; nil when it
	// has none.
	Sound *analyze.Sound
	// OpensWith gives each scene's opening ("start", "cut", "transition"),
	// by scene index, for wording the sound section.
	OpensWith map[int]string
}

// Report renders a checked breakdown as Markdown.
func Report(c Checked, in ReportInput) string {
	r := &reporter{c: c, in: in}
	r.write()
	return r.b.String()
}

type reporter struct {
	c  Checked
	in ReportInput
	b  strings.Builder
}

func (r *reporter) p(format string, a ...any) { fmt.Fprintf(&r.b, format, a...) }

// t writes seconds with 3 decimals, dropping a trailing 0 (3.00, 0.458).
func ts(x float64) string { return strings.TrimSuffix(fmt.Sprintf("%.3f", x), "0") }

func (r *reporter) write() {
	c, b := r.c, r.c.Breakdown
	r.p("# %s\n\n", c.Title)
	r.credit()
	r.p("Direction breakdown of a %s s film, checked by retake-video validate.\n\n", ts(c.Video.DurationSeconds))

	r.p("## Summary\n\n%s\n\n", b.Summary)

	r.p("## Structure\n\n**%s.** %s\n\n", b.Structure.Type, b.Structure.Note)
	r.frames(b.Structure.At)
	if len(c.Acts) > 0 {
		r.p("Acts:\n\n")
		for i, a := range c.Acts {
			r.p("%d. **%s**, %s–%s s\n", i+1, a.Title, ts(a.StartSeconds), ts(a.EndSeconds))
		}
		r.p("\n")
	}

	r.p("## Hook\n\n**On screen:** %s\n\n**Why it holds:** %s\n\n", b.Hook.OnScreen, b.Hook.WhyItHolds)
	r.frames(b.Hook.At)

	r.p("## Beats\n\n")
	for i, bt := range b.Beats {
		r.p("### %d. %s, %s–%s s\n\n", i+1, bt.Purpose, ts(bt.StartSeconds), ts(bt.EndSeconds))
		r.p("**Shot:** %s\n\n", bt.Shot)
		if bt.OnScreenText == nil {
			r.p("**On-screen text:** none\n\n")
		} else {
			r.p("**On-screen text:** %s\n\n", *bt.OnScreenText)
		}
		r.frames(bt.At)
	}

	r.p("## Type\n\n%s\n\n", b.TypeTreatment.Description)
	r.frames(b.TypeTreatment.At)
	r.p("## Colour and ground\n\n%s\n\n", b.ColourAndGround.Description)
	r.frames(b.ColourAndGround.At)

	r.p("## End card\n\n")
	if b.EndCard.Present {
		r.p("**End card:** yes. %s\n\n", b.EndCard.Description)
	} else {
		r.p("**End card:** none. %s\n\n", b.EndCard.Description)
	}
	r.frames(b.EndCard.At)

	r.p("## Ideas to borrow\n\n")
	for i, x := range b.Borrow {
		r.p("%d. %s\n\n", i+1, x.Idea)
		r.frames(x.At)
	}

	r.p("## Uncertainty\n\n")
	if len(b.Uncertainty) == 0 {
		r.p("None noted.\n\n")
	}
	for _, u := range b.Uncertainty {
		r.p("- %s\n", u)
	}
	if len(b.Uncertainty) > 0 {
		r.p("\n")
	}

	r.p("## Unseen stretches\n\n")
	if len(c.Unseen) == 0 {
		r.p("No stretch longer than 2 s went unseen: every part of the film had a sampled frame within 2 s.\n\n")
	} else {
		r.p("No frame was sampled in these stretches. Anything above about them rests only on closer-look stills (from `frames`) cited there:\n\n")
		for _, u := range c.Unseen {
			r.p("- %s–%s s (%s s)%s\n", ts(u.From), ts(u.To), ts(u.To-u.From), sceneList(u.Scenes))
		}
		r.p("\n")
	}

	r.p("## Speech\n\n")
	switch c.SpeechState {
	case "none":
		r.p("The film has no speech.\n\n")
	default:
		r.p("Speech not yet transcribed (speechState: %s).\n\n", c.SpeechState)
	}

	r.sound()

	r.p("## Method\n\n%s\n\n", c.Method.Note)
	r.p("Rubric %s; model %s; %d sampled frames; checked %s.\n", c.Method.Rubric, c.Method.Model, c.Method.SampledFrames, c.Method.CreatedAt)
}

func sceneList(scenes []int) string {
	if len(scenes) == 0 {
		return ""
	}
	s := make([]string, len(scenes))
	for i, n := range scenes {
		s[i] = fmt.Sprint(n)
	}
	if len(s) == 1 {
		return ", in scene " + s[0]
	}
	return ", in scenes " + strings.Join(s, ", ")
}

func (r *reporter) credit() {
	cr := r.in.Credit
	if cr == nil {
		r.p("Local film: `%s`.\n\n", r.c.Video.URL)
		return
	}
	brand := cr.Brand
	if brand == "" {
		brand = "an unnamed brand"
	}
	r.p("**Film by %s**", brand)
	if cr.AuthorName != "" || cr.AuthorHandle != "" {
		author := cr.AuthorName
		if cr.AuthorHandle != "" {
			author = strings.TrimSpace(author + " (@" + cr.AuthorHandle + ")")
		}
		if cr.AuthorURL != "" {
			author = "[" + author + "](" + cr.AuthorURL + ")"
		}
		r.p(", posted by %s", author)
	}
	r.p(".\n\n")
	if cr.SourceURL != "" {
		r.p("- Original post: %s\n", cr.SourceURL)
	}
	if cr.PostURL != "" {
		r.p("- On posts.design: %s\n", cr.PostURL)
	}
	r.p("\nThe film belongs to its brand and author. This breakdown is for study; don't reuse the footage or logos.\n\n")
}

// frames shows the stills a claim cites, linked relative to the report.
func (r *reporter) frames(at []float64) {
	if len(at) == 0 {
		return
	}
	var imgs, missing []string
	for _, x := range at {
		fi, ok := r.image(x)
		if !ok {
			missing = append(missing, ts(x)+" s")
			continue
		}
		label := ts(fi.Seconds) + " s"
		imgs = append(imgs, fmt.Sprintf("![%s](%s %q)", label, r.rel(fi.URL), label))
	}
	if len(imgs) > 0 {
		r.p("%s\n\n", strings.Join(imgs, " "))
	}
	if len(missing) > 0 {
		r.p("(No still on file for %s.)\n\n", strings.Join(missing, ", "))
	}
}

func (r *reporter) image(x float64) (FrameImage, bool) {
	for _, fi := range r.c.FrameImages {
		if math.Abs(fi.Seconds-x) <= AtTolerance+1e-9 {
			return fi, true
		}
	}
	return FrameImage{}, false
}

func (r *reporter) rel(path string) string {
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(r.in.Dir, path); err == nil {
			path = rel
		}
	}
	path = filepath.ToSlash(path)
	if strings.ContainsAny(path, " ()<>") {
		return "<" + path + ">"
	}
	return path
}

func (r *reporter) sound() {
	r.p("## Sound\n\n")
	s := r.in.Sound
	if s == nil {
		r.p("The breakdown has no measured sound section.\n\n")
		return
	}
	if !s.HasAudio {
		r.p("The film has no audio stream, so there is no sound to describe.\n\n")
		return
	}
	if s.Note != "" {
		r.p("%s\n\n", s.Note)
	}
	var loud []string
	if s.IntegratedLoudnessLUFS != nil {
		loud = append(loud, fmt.Sprintf("an integrated loudness of %.1f LUFS", *s.IntegratedLoudnessLUFS))
	}
	if s.TruePeakDBTP != nil {
		loud = append(loud, fmt.Sprintf("a true peak of %.1f dBTP", *s.TruePeakDBTP))
	}
	if len(loud) > 0 {
		r.p("The mix has %s.\n\n", strings.Join(loud, " and "))
	}

	ch := s.SceneChangesOnHits
	switch {
	case ch.SceneChanges == 0:
		r.p("The film is one scene, so no cut can land on a hit.\n\n")
	case ch.Count == 0:
		r.p("None of the %s lands on a hit (within %s s).\n\n", plural(ch.SceneChanges, "scene change"), ts(ch.WithinSeconds))
	default:
		r.p("%d of the %s land on a hit (within %s s):\n\n", ch.Count, plural(ch.SceneChanges, "scene change"), ts(ch.WithinSeconds))
		for _, x := range ch.Changes {
			what := "the cut to"
			if r.in.OpensWith[x.Scene] == "transition" {
				what = "the transition into"
			}
			r.p("- a hit lands on %s scene %d at %s s\n", what, x.Scene, ts(x.Seconds))
		}
		r.p("\n")
	}

	switch {
	case s.HitsDetected == 0:
		r.p("No hits: the level never jumps sharply.\n\n")
	default:
		r.p("%s detected", plural(s.HitsDetected, "hit"))
		if len(s.Hits) < s.HitsDetected {
			r.p("; the %d strongest", len(s.Hits))
		}
		r.p(":\n\n")
		for _, h := range s.Hits {
			note := ""
			if h.Strength >= 0.999 {
				note = " (the strongest)"
			} else {
				note = fmt.Sprintf(" (%d%% of the strongest)", int(math.Round(h.Strength*100)))
			}
			r.p("- %s s%s\n", ts(h.Seconds), note)
		}
		r.p("\n")
	}

	if len(s.Silences) == 0 {
		r.p("The mix is never silent for %s s or more.\n\n", ts(analyze.SilenceMinSeconds))
	} else {
		for _, x := range s.Silences {
			r.p("- The mix is silent from %s s to %s s (%s s).\n", ts(x.From), ts(x.To), ts(x.Seconds))
		}
		r.p("\n")
	}

	if s.Tempo.BPM != nil {
		r.p("A steady beat at about %.0f BPM (confidence %.2f).\n\n", *s.Tempo.BPM, s.Tempo.Confidence)
	} else {
		r.p("No steady beat (confidence %.2f).\n\n", s.Tempo.Confidence)
	}
	if s.Method != "" {
		r.p("_Measured with %s_\n\n", s.Method)
	}
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
