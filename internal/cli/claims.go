package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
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
		usage: "<film> [--changed [--also <numbers>] | --sent]",
		help:  "write claims.md: every sentence of the draft, word for word, with the stills it cites, for the blind re-check; --changed also writes claims-changed.md, the claims new, reworded, or with a still lost or re-extracted since the list last sent to the checker (a still added counts only for a claim naming its time), and --also 12,40 adds those claims, numbered as in that list (fixed by citing stills); --sent marks exactly the list last written (the first one too) as given to the checker, and names any claim changed since it was written",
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
	// NeedsSent says a list to give the checker was written: run claims
	// --sent right after handing it over (the first list too).
	NeedsSent bool     `json:"needsSent"`
	Next      []string `json:"next"`
}

func runClaims(c *Ctx, args []string) (any, error) {
	words, opts, err := parseFlags(args, []string{"also"}, []string{"changed", "sent"})
	if err != nil {
		return nil, err
	}
	if len(words) != 1 {
		return nil, usagef("claims takes one film")
	}
	_, onlyChanged := opts["changed"]
	alsoArg, hasAlso := opts["also"]
	if hasAlso && !onlyChanged {
		return nil, usagef("--also goes with --changed: claims <film> --changed --also <numbers>")
	}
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
	draft, err := readDraft(film, ms, "run claims again")
	if err != nil {
		return nil, err
	}
	// A time only look crops show gets its full frame, for the checker.
	stills, err := claimStills(film, ms)
	if err != nil {
		return nil, err
	}
	for _, t := range bd.CropOnly(stills) {
		lk, err := writeLook(film, ms.m, t, nil, false, nil)
		if err != nil {
			return nil, err
		}
		c.Note("wrote the full frame at %.3f s, which only look crops showed, for the checker: %s", lk.Seconds, lk.Path)
	}
	in, err := claimsInput(film, ms, true)
	if err != nil {
		return nil, err
	}
	in.Before = sentClaims(film)
	in.ChangedRun = onlyChanged
	in.Covered = bd.CoveredText(draft)
	if hasAlso {
		if in.Also, err = alsoClaims(alsoArg, in.Before); err != nil {
			return nil, err
		}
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
	give := path
	if onlyChanged {
		changedPath := film.Path(bd.ChangedFile)
		if err := store.WriteFile(changedPath, []byte(in.ChangedMarkdown(claims))); err != nil {
			return nil, err
		}
		res.ChangedClaims, give = changedPath, changedPath
	}
	// The claims as they stand in the list just written: claims --sent makes
	// exactly them the list sent to the checker, the first list too. Until a
	// list is marked sent, --changed keeps listing every claim changed since
	// the last one, so none goes unchecked.
	handed := len(claims)
	if onlyChanged {
		handed = res.Changed
	}
	if err := store.WriteJSON(film.Path(bd.WrittenFile), writtenList{List: filepath.Base(give), Handed: &handed, Claims: keys}); err != nil {
		return nil, err
	}
	q := quoteArg(filmArg(film))
	task := filepath.Base(film.Path(bd.TaskFile))
	if onlyChanged && res.Changed == 0 {
		// Nothing for the checker: every claim is as last sent.
		res.Next = []string{fmt.Sprintf("No claim is new or changed since the list last sent to the checker, so there is nothing to check: run retake-video validate %s.", q)}
	} else {
		res.NeedsSent = true
		hand := fmt.Sprintf("Give the checker %s and the checker's brief (the Blind re-check section of %s), and nothing else.", give, task)
		if onlyChanged {
			hand = fmt.Sprintf("Give the checker %s, not claims.md (the full list, rewritten for reference), and the checker's brief (the Blind re-check section of %s), and nothing else.", give, task)
		}
		res.Next = []string{
			hand,
			fmt.Sprintf("Run retake-video claims %s --sent right after handing it over, before you edit the draft again: it marks exactly this list as sent (the first list too); until then each claims --changed lists these claims again with any changed since.", q),
		}
	}
	if len(res.Unresolved) > 0 {
		res.Next = append([]string{"Fetch a still for every unresolved time (frames or look) or cite another, then run claims again."}, res.Next...)
	}
	c.Note("%d claims written to %s, %d new or changed since the list last sent to the checker", len(claims), path, res.Changed)
	if onlyChanged && res.Changed > 0 {
		c.Note("the checker gets %s, not %s", give, filepath.Base(path))
	}
	return res, nil
}

// writtenList is claims-written.json: the claims as they stood when the
// list (claims.md or claims-changed.md) was last written, every claim of the
// draft, and Handed, how many of them that list holds (nil: written before
// it was kept, the whole list).
type writtenList struct {
	List   string        `json:"list"`
	Handed *int          `json:"handed,omitempty"`
	Claims []bd.ClaimKey `json:"claims"`
}

// handed is how many claims the list written holds: those handed over.
func (w writtenList) handed() int {
	if w.Handed != nil {
		return *w.Handed
	}
	return len(w.Claims)
}

// readWritten reads claims-written.json (ok false: none written yet). A
// file from before it named its list holds the claims alone.
func readWritten(film store.Film) (writtenList, bool, error) {
	raw, err := os.ReadFile(film.Path(bd.WrittenFile))
	if errors.Is(err, os.ErrNotExist) {
		return writtenList{}, false, nil
	}
	if err != nil {
		return writtenList{}, false, err
	}
	var w writtenList
	if json.Unmarshal(raw, &w) == nil && w.Claims != nil {
		return w, true, nil
	}
	w = writtenList{List: bd.ClaimsFile}
	if err := json.Unmarshal(raw, &w.Claims); err != nil {
		return writtenList{}, false, fmt.Errorf("%s: %w", film.Path(bd.WrittenFile), err)
	}
	return w, true, nil
}

// alsoClaims are the claims --also names ("12,40"), each a number as the
// checker saw it in the list last sent (sent, in claims.md's order).
func alsoClaims(arg string, sent []bd.ClaimKey) ([]bd.ClaimKey, error) {
	if sent == nil {
		return nil, usagef("--also names claims of the list last sent to the checker, and none is marked sent yet: run claims --sent after handing a list over")
	}
	var out []bd.ClaimKey
	for _, f := range strings.FieldsFunc(arg, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(sent) {
			return nil, usagef("--also takes claim numbers from 1 to %d, as in the list last sent to the checker, separated by commas, got %q", len(sent), f)
		}
		out = append(out, sent[n-1])
	}
	if len(out) == 0 {
		return nil, usagef("--also takes claim numbers, separated by commas (--also 12,40)")
	}
	return out, nil
}

// sentClaims are the claims last marked sent to the checker (nil: none).
func sentClaims(film store.Film) []bd.ClaimKey {
	var keys []bd.ClaimKey
	if err := store.ReadJSON(film.Path(bd.ClaimsListFile), &keys); err != nil {
		return nil // none, or unreadable: every claim counts as new
	}
	return keys
}

// readDraft reads and parses the film's draft; then is what to do once one
// is written.
func readDraft(film store.Film, ms filmMeasures, then string) (bd.Draft, error) {
	draftPath := film.Path(bd.DraftFile)
	raw, err := os.ReadFile(draftPath)
	if errors.Is(err, os.ErrNotExist) {
		return bd.Draft{}, fmt.Errorf("no draft breakdown at %s: write it as %s describes, then %s", draftPath, film.Path(bd.TaskFile), then)
	}
	if err != nil {
		return bd.Draft{}, err
	}
	// Claims are listed from whatever parses; validate judges the rest.
	draft, problems := bd.Validate(raw, ms.rules)
	if len(problems) > 0 && problems[0].Path == "draft" {
		return bd.Draft{}, fmt.Errorf("%s: %s", draftPath, problems[0].Message)
	}
	return draft, nil
}

// claimsInput is what the claims are listed from; full adds the measured
// context claims.md prints (scene changes with their camera, sound and
// palette).
func claimsInput(film store.Film, ms filmMeasures, full bool) (bd.Claims, error) {
	stills, err := claimStills(film, ms)
	if err != nil {
		return bd.Claims{}, err
	}
	in := bd.Claims{Title: film.Title, Draft: film.Path(bd.DraftFile), Folder: film.Dir, Opening: ms.rules.Opening, Stills: stills, Frame: ms.rules.Frame}
	if !full {
		for _, s := range ms.scenes {
			sc := bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith}
			if s.Index > 1 {
				sc.Transition = &bd.Transition{Kind: s.Kind, From: s.From, To: s.To}
			}
			in.Scenes = append(in.Scenes, sc)
		}
		return in, nil
	}
	sound, err := ms.m.Sound(film, ms.scenes)
	if err != nil {
		return bd.Claims{}, err
	}
	palette := ms.m.Palette(ms.scenes)
	in.Sound, in.Palette = sound, &palette
	for _, s := range sceneItems(ms.m, ms.scenes, nil) {
		sc := bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith, Camera: s.Camera}
		if tr := s.Transition; tr != nil {
			sc.Transition = &bd.Transition{Kind: tr.Kind, From: tr.From, To: tr.To, Confidence: tr.Confidence, Evidence: tr.Evidence, Still: tr.Still}
		}
		in.Scenes = append(in.Scenes, sc)
	}
	return in, nil
}

// unsent are the draft's claims new or changed since the claims in before,
// each as "<n>. `<field>`: <text>" numbered as in claims.md; nil when the
// draft can't be read.
func unsent(film store.Film, ms filmMeasures, before []bd.ClaimKey) ([]string, error) {
	draft, err := readDraft(film, ms, "list its claims")
	if err != nil {
		return nil, nil
	}
	in, err := claimsInput(film, ms, false)
	if err != nil {
		return nil, err
	}
	in.Before = before
	out := []string{}
	for i, cl := range in.List(draft) {
		if cl.Changed {
			out = append(out, fmt.Sprintf("%d. `%s`: %s", i+1, cl.Field, cl.Text))
		}
	}
	return out, nil
}

type claimsSentResult struct {
	// Sent is how many claims the list marked sent holds (those handed over:
	// only the changed ones for claims-changed.md); Total is every claim of
	// the draft as it stood then, all of them now marked. The next claims
	// --changed lists only claims changed since.
	Sent  int    `json:"sent"`
	Total int    `json:"total"`
	List  string `json:"list"`
	// Of is the list that was marked: claims.md or claims-changed.md, as it
	// was last written.
	Of string `json:"of"`
	// ChangedSince are the claims changed since that list was written (each
	// "<n>. `<field>`: <text>", numbered as in claims.md): the mark does not
	// cover them, and the next claims --changed lists them.
	ChangedSince []string `json:"changedSince"`
	Next         []string `json:"next"`
}

// claimsSent marks the list last written (claims.md or claims-changed.md) as
// given to the checker: the claims as they stood then, not as they stand
// now, become the list --changed compares against.
func claimsSent(c *Ctx, arg string) (any, error) {
	film, err := store.OpenFilm(arg)
	if err != nil {
		return nil, err
	}
	q := quoteArg(filmArg(film))
	w, ok, err := readWritten(film)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("no claims list written yet: run retake-video claims %s first", q)
	}
	list := film.Path(bd.ClaimsListFile)
	if err := store.WriteJSON(list, w.Claims); err != nil {
		return nil, err
	}
	res := claimsSentResult{Sent: w.handed(), Total: len(w.Claims), List: list, Of: w.List, ChangedSince: []string{}}
	if ms, err := measured(film); err == nil {
		since, err := unsent(film, ms, w.Claims)
		if err != nil {
			return nil, err
		}
		if since != nil {
			res.ChangedSince = since
		}
	}
	marked := fmt.Sprintf("Marked the %d claims of %s, as it was last written, as sent to the checker; edits to the draft after it was written are not covered.", w.handed(), w.List)
	if w.handed() != len(w.Claims) {
		marked += fmt.Sprintf(" (The draft had %d claims in total then; the others were as sent before.)", len(w.Claims))
	}
	c.Note("%s", marked)
	if len(res.ChangedSince) > 0 {
		res.Next = []string{marked, fmt.Sprintf("%s changed since that list was written, so the checker has not seen them: %s. The next retake-video claims %s --changed lists them.",
			plural(len(res.ChangedSince), "claim"), strings.Join(res.ChangedSince, " | "), q)}
		c.Note("%s changed since %s was written: the next claims --changed lists them", plural(len(res.ChangedSince), "claim"), w.List)
		return res, nil
	}
	res.Next = []string{marked, fmt.Sprintf("Fix the draft from the checker's answers, then run retake-video claims %s --changed for the claims to check next.", q)}
	return res, nil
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
			out = append(out, bd.Still{Seconds: f.Seconds, Path: f.Path, Sum: fileSum(f.Path)})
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
		s := bd.Still{Seconds: lk.Seconds, Path: path, Look: true, Sum: fileSum(path)}
		s.Crop, s.Grid = lookName(lk.Path)
		clipped := lk.Clipped
		if clipped == nil && s.Crop != nil && !s.Grid {
			// Written before look kept its clipped edges: measure the image.
			clipped = remeasure(path, *s.Crop, ms.m.Info.Width, ms.m.Info.Height)
		}
		across := slices.Contains(clipped, "left") || slices.Contains(clipped, "right")
		down := slices.Contains(clipped, "top") || slices.Contains(clipped, "bottom")
		s.Clipped, s.Sizeless, s.Empty = clipped, across && down, lk.Empty
		ds = append(ds, dated{s, st.ModTime().UnixNano()})
	}
	slices.SortStableFunc(ds, func(a, b dated) int { return int(min(max(a.mod-b.mod, -1), 1)) })
	for i, d := range ds {
		d.Order = i
		out = append(out, d.Still)
	}
	return out, nil
}

// fileSum is a checksum of a still's file ("" when it can't be read): a
// still re-extracted into another picture under its name has another.
func fileSum(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := fnv.New64a()
	h.Write(b)
	return strconv.FormatUint(h.Sum64(), 16)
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
