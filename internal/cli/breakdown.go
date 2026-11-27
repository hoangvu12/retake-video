package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/hoangvu12/retake-video/internal/analyze"
	"github.com/hoangvu12/retake-video/internal/bd"
	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("breakdown", command{
		usage: "<film>",
		help:  "the film's direction breakdown; prepares a task for the agent when none is checked yet",
		run:   runBreakdown,
	})
}

// sampledVersion changes whenever sampling changes, so old samples are
// redone.
const sampledVersion = 1

// sampledRecord is <film>/sampled.json: the frames picked at prepare time
// and the stretches they leave unseen. Paths are relative to the film
// folder, with forward slashes, as in requested.json.
type sampledRecord struct {
	Version int               `json:"version"`
	Source  string            `json:"source"` // the film's fingerprint when sampled
	Frames  []store.SeenFrame `json:"frames"`
	Unseen  []bd.Unseen       `json:"unseen"`
}

type videoFacts struct {
	URL             string  `json:"url"`
	Role            string  `json:"role"`
	DurationSeconds float64 `json:"durationSeconds"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	FPS             float64 `json:"fps"`
	HasAudio        bool    `json:"hasAudio"`
}

// prepareResult is `breakdown` on a film with no checked breakdown.
type prepareResult struct {
	Key            filmKey     `json:"key"`
	Title          string      `json:"title"`
	URL            *string     `json:"url"`
	SourceURL      *string     `json:"sourceUrl"`
	State          string      `json:"state"` // "needs-writing"
	Video          videoFacts  `json:"video"`
	Folder         string      `json:"folder"`
	Task           string      `json:"task"`    // the task file to read
	Draft          string      `json:"draft"`   // where the agent writes its draft
	Sampled        string      `json:"sampled"` // sampled.json
	SummaryOpening string      `json:"summaryOpening"`
	SampledFrames  int         `json:"sampledFrames"`
	Frames         []bd.Frame  `json:"frames"` // absolute paths
	Unseen         []bd.Unseen `json:"unseen"`
	SceneCount     int         `json:"sceneCount"`
	Scenes         []sceneItem `json:"scenes"`
	// Sound is the measured sound section (see analyze.Sound).
	Sound *analyze.Sound `json:"sound"`
	Next  []string       `json:"next"`
}

func runBreakdown(c *Ctx, args []string) (any, error) {
	if len(args) != 1 {
		return nil, usagef("breakdown takes one film")
	}
	film, err := store.OpenFilm(args[0])
	if err != nil {
		return nil, err
	}
	checked, stale, err := checkedBreakdown(film)
	if err != nil {
		return nil, err
	}
	if checked != nil {
		return checked, nil
	}
	if stale {
		// The draft (or the sampling, or the source) changed after the
		// last pass: the checked file no longer stands.
		if err := os.Remove(film.Path(bd.CheckedFile)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		c.Note("the checked breakdown was older than %s or the frames it cites; it was removed: run retake-video validate again", film.Path(bd.DraftFile))
	}
	return prepare(c, film)
}

func prepare(c *Ctx, film store.Film) (any, error) {
	m, cached, err := analyze.Load(film)
	if err != nil {
		return nil, err
	}
	if !cached {
		c.Note("measured %s into %s", film.Video, film.Dir)
	}
	scenes := m.Scenes()
	rec, err := sample(c, film, m, scenes)
	if err != nil {
		return nil, err
	}

	sound, err := m.Sound(film, scenes)
	if err != nil {
		return nil, err
	}

	dur := m.Duration()
	res := prepareResult{
		Key:       filmKey{Kind: film.Kind, ID: film.ID},
		Title:     film.Title,
		URL:       optional(film.URL),
		SourceURL: optional(film.SourceURL),
		State:     "needs-writing",
		Video: videoFacts{URL: film.Video, Role: "analysis", DurationSeconds: round(dur, 3),
			Width: m.Info.Width, Height: m.Info.Height, FPS: round(m.Info.FPS, 3), HasAudio: m.Info.HasAudio},
		Folder:         film.Dir,
		Task:           film.Path(bd.TaskFile),
		Draft:          film.Path(bd.DraftFile),
		Sampled:        film.Path(bd.SampledFile),
		SummaryOpening: bd.Opening(dur, m.Info.Width, m.Info.Height, len(scenes)),
		SampledFrames:  len(rec.Frames),
		Frames:         make([]bd.Frame, len(rec.Frames)),
		Unseen:         rec.Unseen,
		SceneCount:     len(scenes),
		Scenes:         []sceneItem{},
		Sound:          sound,
		Next:           bd.NextSteps(filmArg(film), film.Path(bd.DraftFile)),
	}
	for i, fr := range rec.Frames {
		res.Frames[i] = bd.Frame{Seconds: fr.Seconds, Path: film.Path(filepath.FromSlash(fr.Path))}
	}
	task := bd.Task{
		Title: film.Title, Film: filmArg(film), Video: film.Video, Folder: film.Dir, Draft: res.Draft,
		Width: m.Info.Width, Height: m.Info.Height, FPS: m.Info.FPS, HasAudio: m.Info.HasAudio,
		Duration: res.Video.DurationSeconds, Opening: res.SummaryOpening,
		Frames: res.Frames, Unseen: res.Unseen, Sound: res.Sound,
	}
	for _, s := range scenes {
		item := sceneItem{Index: s.Index, Start: round(s.Start, 3), End: round(s.End, 3), Seconds: round(s.End-s.Start, 2),
			OpensWith: s.OpensWith, Stills: []still{}, Beats: []any{}}
		for _, fr := range res.Frames {
			if fr.Seconds >= item.Start-0.0005 && fr.Seconds < item.End-0.0005 {
				item.Stills = append(item.Stills, still{Time: fr.Seconds, URL: fr.Path})
			}
		}
		res.Scenes = append(res.Scenes, item)
		task.Scenes = append(task.Scenes, bd.Scene{Index: s.Index, Start: item.Start, End: item.End, OpensWith: s.OpensWith})
	}
	if err := store.WriteFile(res.Task, []byte(task.Markdown())); err != nil {
		return nil, err
	}
	c.Note("%s: %d frames sampled, %d unseen stretches; task written to %s", film.Title, len(res.Frames), len(res.Unseen), res.Task)
	return res, nil
}

// filmArg is how later commands should name the film.
func filmArg(f store.Film) string {
	if f.Kind == store.KindLocal {
		return f.Video
	}
	return f.ID
}

// sample returns the film's sampled frames, from sampled.json while the
// source, the sampling and every still are unchanged, else by sampling and
// writing the stills afresh.
func sample(c *Ctx, film store.Film, m *analyze.Measure, scenes []analyze.Scene) (sampledRecord, error) {
	fp, err := film.Fingerprint()
	if err != nil {
		return sampledRecord{}, err
	}
	var rec sampledRecord
	if store.ReadJSON(film.Path(bd.SampledFile), &rec) == nil && rec.Version == sampledVersion && rec.Source == fp && len(rec.Frames) > 0 {
		ok := true
		for _, fr := range rec.Frames {
			if _, err := os.Stat(film.Path(filepath.FromSlash(fr.Path))); err != nil {
				ok = false
				break
			}
		}
		if ok {
			c.Note("using the frames sampled before in %s", film.Path(bd.SampledDir))
			return rec, nil
		}
	}

	sharp, err := m.Sharpness(film)
	if err != nil {
		return sampledRecord{}, err
	}
	picks := m.Sample(scenes, sharp)
	dir := film.Path(bd.SampledDir)
	if err := os.RemoveAll(dir); err != nil {
		return sampledRecord{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return sampledRecord{}, err
	}
	rec = sampledRecord{Version: sampledVersion, Source: fp, Frames: make([]store.SeenFrame, len(picks))}
	times := make([]float64, len(picks))
	for k, i := range picks {
		t := round(float64(i)/m.FPS, 3)
		times[k] = t
		rec.Frames[k] = store.SeenFrame{Seconds: t, Path: fmt.Sprintf("%s/%08.3f.jpg", bd.SampledDir, t)}
	}
	if err := writeStills(film, m, picks, rec.Frames); err != nil {
		return sampledRecord{}, err
	}
	rec.Unseen = []bd.Unseen{}
	for _, u := range analyze.UnseenStretches(times, round(m.Duration(), 3), scenes) {
		rec.Unseen = append(rec.Unseen, bd.Unseen{From: u.From, To: u.To, Scenes: u.Scenes})
	}
	if err := store.WriteJSON(film.Path(bd.SampledFile), rec); err != nil {
		return sampledRecord{}, err
	}
	return rec, nil
}

// writeStills writes the picked analysis frames as 960 px JPEGs, a few
// ffmpeg processes at a time.
func writeStills(film store.Film, m *analyze.Measure, picks []int, frames []store.SeenFrame) error {
	jobs := make(chan int)
	errs := make([]error, len(picks))
	var wg sync.WaitGroup
	for range min(len(picks), max(1, runtime.NumCPU()/2), 6) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range jobs {
				// Seek a quarter frame early: ffmpeg returns the first
				// frame at or after the seek time, which is frame i.
				t := max(0, (float64(picks[k])-0.25)/m.FPS)
				errs[k] = ff.Still(film.Video, t, bd.FrameWidth, film.Path(filepath.FromSlash(frames[k].Path)))
			}
		}()
	}
	for k := range picks {
		jobs <- k
	}
	close(jobs)
	wg.Wait()
	for k, err := range errs {
		if err != nil {
			return fmt.Errorf("sampled frame at %.3f s: %w", frames[k].Seconds, err)
		}
	}
	return nil
}
