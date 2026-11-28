package cli

import (
	"encoding/json"
	"fmt"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("report", command{
		usage: "<film>",
		help:  "write the checked breakdown as readable Markdown (report.md, with the cited frames inline) in the film's folder",
		run:   runReport,
	})
}

type reportResult struct {
	Report string `json:"report"`
	// Note names the claims changed since the last list marked sent to the
	// checker (claims --sent), as validate warns; empty when there are none.
	Note string `json:"note,omitempty"`
}

func runReport(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("report takes one film")
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return nil, err
	}
	checked, stale, err := checkedBreakdown(film)
	if err != nil {
		return nil, err
	}
	q := quoteArg(filmArg(film))
	if stale {
		return nil, fmt.Errorf("the checked breakdown of %s is older than %s or the frames it cites (or its source changed), so it no longer stands: run retake-video validate %s again (or retake-video breakdown %s if the film needs preparing again), then report",
			film.Title, film.Path(bd.DraftFile), q, q)
	}
	if checked == nil {
		return nil, fmt.Errorf("%s has no checked breakdown yet: run retake-video breakdown %s, write the draft it asks for, then run retake-video validate %s until it passes, then report",
			film.Title, q, q)
	}

	in := bd.ReportInput{Dir: film.Dir, OpensWith: map[int]string{}}
	if p, ok := film.Post(); ok {
		in.Credit = &bd.Credit{Brand: p.Brand, AuthorName: p.Author.Name, AuthorHandle: p.Author.Handle,
			AuthorURL: p.Author.URL, PostURL: p.URL, SourceURL: p.SourceURL}
	}
	if checked.Sound != nil {
		// The sound section was read back as plain JSON; give it its type.
		raw, err := json.Marshal(checked.Sound)
		if err != nil {
			return nil, err
		}
		var s analyze.Sound
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("the sound section of %s: %w", film.Path(bd.CheckedFile), err)
		}
		in.Sound = &s
	}
	m, _, err := analyze.Load(film)
	if err != nil {
		return nil, err
	}
	for _, s := range m.Scenes() {
		in.OpensWith[s.Index] = s.OpensWith
	}

	path := film.Path(bd.ReportFile)
	if err := store.WriteFile(path, []byte(bd.Report(*checked, in))); err != nil {
		return nil, err
	}
	c.Note("%s: report written to %s", film.Title, path)
	res := reportResult{Report: path}
	// Claims no checker has seen: the same note as validate's warning.
	if ms, err := measured(film); err == nil {
		w, err := uncheckedClaims(film, ms)
		if err != nil {
			return nil, err
		}
		if w != nil {
			res.Note = "unchecked claims: " + w.Message
			c.Note("%s", res.Note)
		}
	}
	return res, nil
}
