package cli

import (
	"cmp"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // still sizes
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("frames", command{
		usage: "<film> <scene> [--from <seconds>] [--to <seconds>] [--step <seconds>] [--sheet] | <film> --index",
		help:  "write stills a quarter second (or --step) apart across one scene, or the part of it from --from to --to; --sheet also tiles them into contact sheets with their seconds printed; --index lists every still you may cite (sampled or fetched) with its seconds, scene and path",
		run:   runFrames,
	})
}

const (
	stillWidth = 960  // px, every still the CLI writes
	frameStep  = 0.25 // seconds between requested stills
)

// frameItem is one still: the exact time of the frame it shows, and its
// full path.
type frameItem struct {
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

type framesResult struct {
	Scene  int         `json:"scene"`
	Start  float64     `json:"start"`
	End    float64     `json:"end"`
	Stills []frameItem `json:"stills"`
	// Sheets are the contact sheets of the stills (with --sheet): up to 25
	// stills each, tiled with their seconds printed. Not citable.
	Sheets []string `json:"sheets,omitempty"`
}

// print writes the result compactly: the scene on the first line, then one
// line per still with its seconds and path, then the sheets.
func (r framesResult) print(w io.Writer) error {
	num := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	var b strings.Builder
	fmt.Fprintf(&b, `{"scene": %d, "start": %s, "end": %s, "stills": [`, r.Scene, num(r.Start), num(r.End))
	for i, s := range r.Stills {
		path, err := json.Marshal(s.Path)
		if err != nil {
			return err
		}
		sep := ","
		if i == len(r.Stills)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "\n  {\"seconds\": %s, \"path\": %s}%s", num(s.Seconds), path, sep)
	}
	b.WriteString("\n]")
	if len(r.Sheets) > 0 {
		sheets, err := json.Marshal(r.Sheets)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, `, "sheets": %s`, sheets)
	}
	b.WriteString("}\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// sceneOf resolves a command's <film> <scene> arguments.
func sceneOf(c *Ctx, name string, args []string) (store.Film, *analyze.Measure, analyze.Scene, error) {
	var none analyze.Scene
	if len(args) != 2 {
		return store.Film{}, nil, none, usagef("%s takes a film and a scene number", name)
	}
	n, err := strconv.Atoi(args[1])
	if err != nil {
		return store.Film{}, nil, none, usagef("scene must be a whole number, got %q", args[1])
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return store.Film{}, nil, none, err
	}
	m, cached, err := analyze.Load(film)
	if err != nil {
		return store.Film{}, nil, none, err
	}
	if !cached {
		c.Note("measured %s into %s", film.Video, film.Dir)
	}
	scenes := m.Scenes()
	if n < 1 || n > len(scenes) {
		return store.Film{}, nil, none, fmt.Errorf("scene %d is out of range: %s has %s, so the scene must be %s",
			n, film.Title, plural(len(scenes), "scene"), rangeText(len(scenes)))
	}
	return film, m, scenes[n-1], nil
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func rangeText(n int) string {
	if n == 1 {
		return "1"
	}
	return fmt.Sprintf("1 to %d", n)
}

// frameTimes are from, from+step, … before to, and to itself when last
// says so, each moved to the film's frame nearest it (frame indexes, each
// once).
func frameTimes(m *analyze.Measure, from, to, step float64, last bool) []int {
	var ks []int
	add := func(t float64) {
		if k := m.SourceFrame(t); len(ks) == 0 || ks[len(ks)-1] < k {
			ks = append(ks, k)
		}
	}
	for k := 0; ; k++ {
		t := from + float64(k)*step
		if t >= to-0.0005 {
			break
		}
		add(t)
	}
	if last {
		add(to)
	}
	return ks
}

// lookDir holds the stills `look` writes, in the film folder.
const lookDir = "look"

// seenStill is a still of the film already on disk that shows the frame at
// t: a sampled one, else one `frames` wrote. Stills from `look` don't count
// (they may be a crop or carry a grid). The path is relative to the film
// folder; requested says it is in requested.json rather than sampled.json.
func seenStill(film store.Film, t float64) (fr store.SeenFrame, requested, ok bool, err error) {
	on := func(f store.SeenFrame) bool {
		_, err := os.Stat(film.Path(filepath.FromSlash(f.Path)))
		return err == nil
	}
	rec, sampled, err := bd.ReadSampled(film)
	if err != nil {
		return fr, false, false, err
	}
	if sampled {
		for _, f := range rec.Frames {
			if math.Abs(f.Seconds-t) < 0.0005 && on(f) {
				return f, false, true, nil
			}
		}
	}
	f, ok, err := film.RequestedFrame(t)
	if err != nil || !ok || strings.HasPrefix(f.Path, lookDir+"/") {
		return fr, false, false, err
	}
	return f, true, true, nil
}

func runFrames(c *Ctx, args []string) (any, error) {
	words, opts, err := parseFlags(args, []string{"from", "to", "step"}, []string{"sheet", "index"})
	if err != nil {
		return nil, err
	}
	if _, ok := opts["index"]; ok {
		if len(words) != 1 || len(opts) > 1 {
			return nil, usagef("frames --index takes one film and nothing else")
		}
		return framesIndex(words[0])
	}
	step := frameStep
	if v, ok := opts["step"]; ok {
		if step, err = strconv.ParseFloat(v, 64); err != nil || step <= 0 {
			return nil, usagef("--step takes seconds between stills, above 0, got %q", v)
		}
	}
	film, m, sc, err := sceneOf(c, "frames", words)
	if err != nil {
		return nil, err
	}
	from, to, last := sc.Start, sc.End, false
	for name, at := range map[string]*float64{"from": &from, "to": &to} {
		v, set := opts[name]
		if !set {
			continue
		}
		s, err := strconv.ParseFloat(v, 64)
		if err != nil || s < 0 {
			return nil, usagef("--%s takes seconds, got %q", name, v)
		}
		*at = s
	}
	if _, set := opts["to"]; set && to < sc.End-0.0005 {
		last = true // the stretch's own end, often a sampled frame
	}
	from, to = max(from, sc.Start), min(to, sc.End)
	if to-from < -0.0005 || (to-from < 0.0005 && !last) {
		return nil, fmt.Errorf("--from %s --to %s holds no part of scene %d (%.3f to %.3f s)",
			opts["from"], opts["to"], sc.Index, sc.Start, sc.End)
	}
	res := framesResult{Scene: sc.Index, Start: round(sc.Start, 3), End: round(sc.End, 3), Stills: []frameItem{}}
	dir := filepath.Join("frames", fmt.Sprintf("scene-%d", sc.Index))
	if err := os.MkdirAll(film.Path(dir), 0o755); err != nil {
		return nil, err
	}
	var add []store.SeenFrame
	made, reused := 0, 0
	ks := frameTimes(m, from, to, step, last)
	c.Note("scene %d: writing up to %d stills, %.3f to %.3f s…", sc.Index, len(ks), from, to)
	for _, k := range ks {
		t := m.FrameSeconds(k)
		fr, _, ok, err := seenStill(film, t)
		if err != nil {
			return nil, err
		}
		if ok {
			reused++
		} else {
			fr = store.SeenFrame{Seconds: t, Path: filepath.ToSlash(filepath.Join(dir, fmt.Sprintf("%08.3f.jpg", t)))}
			// Through a temporary file: another `frames` on this scene may
			// be reading the same still.
			err := store.WriteVia(film.Path(filepath.FromSlash(fr.Path)), func(tmp string) error {
				return ff.Still(film.Video, m.SourceFPS(), k, stillWidth, tmp)
			})
			if err != nil {
				return nil, fmt.Errorf("still at %.3f s: %w", t, err)
			}
			add = append(add, fr)
			made++
		}
		res.Stills = append(res.Stills, frameItem{Seconds: t, Path: film.Path(filepath.FromSlash(fr.Path))})
	}
	if err := film.AddRequestedFrames(add); err != nil {
		return nil, err
	}
	c.Note("scene %d: %d stills written, %d reused; they count as seen (cite them by seconds)", sc.Index, made, reused)
	if _, ok := opts["sheet"]; ok {
		base := film.Path(filepath.Join(dir, fmt.Sprintf("sheet_%08.3f-%08.3f", from, to)))
		if res.Sheets, err = writeSheets(res.Stills, base); err != nil {
			return nil, err
		}
		c.Note("scene %d: %s of the stills with their seconds (not citable: cite the stills)", sc.Index, plural(len(res.Sheets), "contact sheet"))
	}
	return res, nil
}

func jpegSize(path string) (int, int, error) {
	fh, err := store.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer fh.Close()
	cfg, _, err := image.DecodeConfig(fh)
	if err != nil {
		return 0, 0, err
	}
	return cfg.Width, cfg.Height, nil
}

// indexItem is one citable still in the index: the exact time of its frame,
// its scene and its full path.
type indexItem struct {
	Seconds float64
	Scene   int
	Path    string
}

type indexResult struct{ Stills []indexItem }

// print writes the index one still a line, as {"stills": [...]}.
func (r indexResult) print(w io.Writer) error {
	var b strings.Builder
	b.WriteString(`{"stills": [`)
	for i, s := range r.Stills {
		path, err := json.Marshal(s.Path)
		if err != nil {
			return err
		}
		sep := ","
		if i == len(r.Stills)-1 {
			sep = ""
		}
		fmt.Fprintf(&b, "\n  {\"seconds\": %s, \"scene\": %d, \"path\": %s}%s", strconv.FormatFloat(s.Seconds, 'f', -1, 64), s.Scene, path, sep)
	}
	b.WriteString("\n]}\n")
	_, err := io.WriteString(w, b.String())
	return err
}

// framesIndex lists every still of the film a draft may cite: the sampled
// frames and every still fetched since (with frames or look), each once, in
// time order.
func framesIndex(arg string) (any, error) {
	film, err := store.OpenFilm(arg)
	if err != nil {
		return nil, err
	}
	ms, err := measured(film)
	if err != nil {
		return nil, err
	}
	res := indexResult{Stills: []indexItem{}}
	seen := map[string]bool{}
	for _, f := range append(append([]bd.Frame{}, ms.parts.Sampled...), ms.parts.Requested...) {
		key := fmt.Sprintf("%.3f", f.Seconds)
		if seen[key] {
			continue
		}
		seen[key] = true
		scene := 1
		for _, sc := range ms.scenes {
			if sc.Start <= f.Seconds+0.0005 {
				scene = sc.Index
			}
		}
		res.Stills = append(res.Stills, indexItem{Seconds: f.Seconds, Scene: scene, Path: f.Path})
	}
	slices.SortStableFunc(res.Stills, func(a, b indexItem) int { return cmp.Compare(a.Seconds, b.Seconds) })
	return res, nil
}
