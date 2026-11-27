package cli

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("claims", command{
		usage: "<film>",
		help:  "write claims.md: every sentence of the draft, word for word, with the stills it cites, for the blind re-check",
		run:   runClaims,
	})
}

type claimsResult struct {
	Claims string `json:"claims"` // claims.md
	Count  int    `json:"count"`  // numbered claims in it
	// Unresolved are the cited times no still on disk shows.
	Unresolved []float64 `json:"unresolved"`
	Next       []string  `json:"next"`
}

func runClaims(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("claims takes one film")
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
		return nil, fmt.Errorf("no draft breakdown at %s: write it as %s describes, then run claims again", draftPath, film.Path(bd.TaskFile))
	}
	if err != nil {
		return nil, err
	}
	// Claims are listed from whatever parses; validate judges the rest.
	draft, problems := bd.Validate(raw, ms.rules)
	if len(problems) > 0 && problems[0].Path == "draft" {
		return nil, fmt.Errorf("%s: %s", draftPath, problems[0].Message)
	}

	looks, err := film.Looks()
	if err != nil {
		return nil, err
	}
	stills := append(append(append([]bd.Frame{}, ms.parts.Sampled...), ms.parts.Requested...), absFrames(film, looks)...)
	in := bd.Claims{Title: film.Title, Draft: draftPath, Opening: ms.rules.Opening, Stills: stills}
	for _, s := range sceneItems(ms.m, ms.scenes, nil) {
		sc := bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith, Camera: s.Camera}
		if tr := s.Transition; tr != nil {
			sc.Transition = &bd.Transition{Kind: tr.Kind, From: tr.From, To: tr.To, Confidence: tr.Confidence, Evidence: tr.Evidence, Still: tr.Still}
		}
		in.Scenes = append(in.Scenes, sc)
	}
	md, claims := in.Markdown(draft)
	path := film.Path(bd.ClaimsFile)
	if err := store.WriteFile(path, []byte(md)); err != nil {
		return nil, err
	}
	res := claimsResult{Claims: path, Count: len(claims), Unresolved: []float64{}}
	for _, cl := range claims {
		for _, t := range cl.Missing {
			if !slices.Contains(res.Unresolved, t) {
				res.Unresolved = append(res.Unresolved, t)
			}
		}
	}
	slices.Sort(res.Unresolved)
	task := filepath.Base(film.Path(bd.TaskFile))
	res.Next = []string{fmt.Sprintf("Give the checker %s and the checker's brief (the Blind re-check section of %s), and nothing else.", path, task)}
	if len(res.Unresolved) > 0 {
		res.Next = append([]string{"Fetch a still for every unresolved time (frames or look) or cite another, then run claims again."}, res.Next...)
	}
	c.Note("%d claims written to %s", len(claims), path)
	return res, nil
}
