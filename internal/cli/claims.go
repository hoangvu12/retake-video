package cli

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("claims", command{
		usage: "<film> [--changed | --sent]",
		help:  "write claims.md: every sentence of the draft, word for word, with the stills it cites, for the blind re-check; --changed also writes claims-changed.md, the claims new, reworded or citing other stills since the list last sent to the checker; --sent marks the list last written as given to the checker (the first claims run is marked by itself)",
		run:   runClaims,
	})
}

type claimsResult struct {
	Claims string `json:"claims"` // claims.md
	Count  int    `json:"count"`  // numbered claims in it
	// Changed is how many claims are new or changed since the list last sent
	// to the checker (see runClaims); ChangedClaims is the file listing only
	// them (with --changed).
	Changed       int    `json:"changed"`
	ChangedClaims string `json:"changedClaims,omitempty"`
	// Unresolved are the cited times no still on disk shows.
	Unresolved []float64 `json:"unresolved"`
	Next       []string  `json:"next"`
}

func runClaims(c *Ctx, args []string) (any, error) {
	words, opts, err := parseFlags(args, nil, []string{"changed", "sent"})
	if err != nil {
		return nil, err
	}
	if len(words) != 1 {
		return nil, usagef("claims takes one film")
	}
	_, onlyChanged := opts["changed"]
	if _, sent := opts["sent"]; sent {
		if onlyChanged {
			return nil, usagef("claims takes --changed or --sent, not both")
		}
		return claimsSent(c, words[0])
	}
	film, err := store.OpenFilm(words[0])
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

	stills, err := claimStills(film, ms)
	if err != nil {
		return nil, err
	}
	sound, err := ms.m.Sound(film, ms.scenes)
	if err != nil {
		return nil, err
	}
	palette := ms.m.Palette(ms.scenes)
	in := bd.Claims{Title: film.Title, Draft: draftPath, Folder: film.Dir, Opening: ms.rules.Opening, Stills: stills, Sound: sound, Palette: &palette}
	for _, s := range sceneItems(ms.m, ms.scenes, nil) {
		sc := bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith, Camera: s.Camera}
		if tr := s.Transition; tr != nil {
			sc.Transition = &bd.Transition{Kind: tr.Kind, From: tr.From, To: tr.To, Confidence: tr.Confidence, Evidence: tr.Evidence, Still: tr.Still}
		}
		in.Scenes = append(in.Scenes, sc)
	}
	listPath := film.Path(bd.ClaimsListFile)
	if err := store.ReadJSON(listPath, &in.Before); err != nil && !errors.Is(err, os.ErrNotExist) {
		in.Before = nil // an unreadable list: every claim counts as new
	}
	md, claims := in.Markdown(draft)
	path := film.Path(bd.ClaimsFile)
	if err := store.WriteFile(path, []byte(md)); err != nil {
		return nil, err
	}
	res := claimsResult{Claims: path, Count: len(claims), Unresolved: []float64{}}
	keys := make([]bd.ClaimKey, len(claims))
	for i, cl := range claims {
		keys[i] = cl.Key()
		if cl.Changed {
			res.Changed++
		}
		for _, t := range cl.Missing {
			if !slices.Contains(res.Unresolved, t) {
				res.Unresolved = append(res.Unresolved, t)
			}
		}
	}
	slices.Sort(res.Unresolved)
	changedPath := film.Path(bd.ChangedFile)
	if onlyChanged {
		if err := store.WriteFile(changedPath, []byte(in.ChangedMarkdown(claims))); err != nil {
			return nil, err
		}
		res.ChangedClaims = changedPath
	}
	// The claims as they stand in the list just written: claims --sent makes
	// them the list sent to the checker. The first run's whole claims.md is
	// sent by itself. Until a list is marked sent, --changed keeps listing
	// every claim changed since the last one, so none goes unchecked.
	if err := store.WriteJSON(film.Path(bd.WrittenFile), keys); err != nil {
		return nil, err
	}
	if _, err := os.Stat(listPath); errors.Is(err, os.ErrNotExist) {
		if err := store.WriteJSON(listPath, keys); err != nil {
			return nil, err
		}
	}
	task := filepath.Base(film.Path(bd.TaskFile))
	give := path
	if onlyChanged {
		give = changedPath
	}
	res.Next = []string{fmt.Sprintf("Give the checker %s and the checker's brief (the Blind re-check section of %s), and nothing else.", give, task)}
	switch {
	case onlyChanged && res.Changed == 0:
		// Nothing for the checker: every claim is as last sent.
		res.Next = []string{fmt.Sprintf("No claim is new or changed since the list last sent to the checker, so there is nothing to check: run retake-video validate %s.", quoteArg(filmArg(film)))}
	case onlyChanged:
		res.Next = append(res.Next, fmt.Sprintf("Once the checker has it, run retake-video claims %s --sent; until then each claims --changed lists these claims again with any changed since.", quoteArg(filmArg(film))))
	}
	if len(res.Unresolved) > 0 {
		res.Next = append([]string{"Fetch a still for every unresolved time (frames or look) or cite another, then run claims again."}, res.Next...)
	}
	c.Note("%d claims written to %s, %d new or changed since the list last sent to the checker", len(claims), path, res.Changed)
	return res, nil
}

type claimsSentResult struct {
	// Sent is how many claims the list marked sent holds; the next claims
	// --changed lists only claims changed since.
	Sent int      `json:"sent"`
	List string   `json:"list"`
	Next []string `json:"next"`
}

// claimsSent marks the list last written (claims.md or claims-changed.md) as
// given to the checker: the claims as they stood then become the list
// --changed compares against.
func claimsSent(c *Ctx, arg string) (any, error) {
	film, err := store.OpenFilm(arg)
	if err != nil {
		return nil, err
	}
	var keys []bd.ClaimKey
	if err := store.ReadJSON(film.Path(bd.WrittenFile), &keys); errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("no claims list written yet: run retake-video claims %s first", quoteArg(filmArg(film)))
	} else if err != nil {
		return nil, err
	}
	list := film.Path(bd.ClaimsListFile)
	if err := store.WriteJSON(list, keys); err != nil {
		return nil, err
	}
	c.Note("%d claims marked as sent to the checker", len(keys))
	return claimsSentResult{Sent: len(keys), List: list, Next: []string{fmt.Sprintf(
		"Fix the draft from the checker's answers, then run retake-video claims %s --changed for the claims to check next.", quoteArg(filmArg(film)))}}, nil
}

// claimStills are every still of the film on disk a claim may cite:
// sampled, fetched with frames, and look images, each look image with its
// crop, grid and whether its content box was clipped both across and down,
// ranked by when it was written.
func claimStills(film store.Film, ms filmMeasures) ([]bd.Still, error) {
	var out []bd.Still
	for _, f := range append(append([]bd.Frame{}, ms.parts.Sampled...), ms.parts.Requested...) {
		// A look image a claim made citable is listed with the looks below.
		if !isLookPath(film, f.Path) {
			out = append(out, bd.Still{Seconds: f.Seconds, Path: f.Path})
		}
	}
	looks, err := film.Looks()
	if err != nil {
		return nil, err
	}
	type dated struct {
		bd.Still
		mod int64
	}
	var ds []dated
	for _, lk := range looks {
		path := film.Path(filepath.FromSlash(lk.Path))
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		s := bd.Still{Seconds: lk.Seconds, Path: path, Look: true}
		s.Crop, s.Grid = lookName(lk.Path)
		clipped := lk.Clipped
		if clipped == nil && s.Crop != nil && !s.Grid {
			// Written before look kept its clipped edges: measure the image.
			clipped = remeasure(path, *s.Crop, ms.m.Info.Width, ms.m.Info.Height)
		}
		across := slices.Contains(clipped, "left") || slices.Contains(clipped, "right")
		down := slices.Contains(clipped, "top") || slices.Contains(clipped, "bottom")
		s.Sizeless = across && down
		ds = append(ds, dated{s, st.ModTime().UnixNano()})
	}
	slices.SortStableFunc(ds, func(a, b dated) int { return int(min(max(a.mod-b.mod, -1), 1)) })
	for i, d := range ds {
		d.Order = i
		out = append(out, d.Still)
	}
	return out, nil
}

func isLookPath(film store.Film, path string) bool {
	rel, err := filepath.Rel(film.Dir, path)
	return err == nil && strings.HasPrefix(filepath.ToSlash(rel), lookDir+"/")
}

// lookName reads a look image's crop (nil: the whole frame) and grid from
// its name, <seconds>[_crop-<x>-<y>-<w>-<h>][_grid].jpg.
func lookName(rel string) (*[4]float64, bool) {
	name := strings.TrimSuffix(filepath.Base(filepath.FromSlash(rel)), ".jpg")
	grid := strings.HasSuffix(name, "_grid")
	name = strings.TrimSuffix(name, "_grid")
	i := strings.Index(name, "_crop-")
	if i < 0 {
		return nil, grid
	}
	parts := strings.Split(name[i+len("_crop-"):], "-")
	if len(parts) != 4 {
		return nil, grid
	}
	var crop [4]float64
	for k, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return nil, grid
		}
		crop[k] = v
	}
	return &crop, grid
}

// remeasure measures a look crop's image again for the edges its content
// box runs into; none when the image can't be read.
func remeasure(path string, crop [4]float64, W, H int) []string {
	fh, err := store.Open(path)
	if err != nil {
		return []string{}
	}
	defer fh.Close()
	img, _, err := image.Decode(fh)
	if err != nil {
		return []string{}
	}
	rgba := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()))
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	r := cropRect(&box{X: crop[0], Y: crop[1], W: crop[2], H: crop[3]}, W, H)
	if r.Dx() != rgba.Rect.Dx() || r.Dy() != rgba.Rect.Dy() {
		return []string{}
	}
	var res lookResult
	measureLook(rgba, r, W, H, nil, &res)
	return lookClipped(res.Content)
}
