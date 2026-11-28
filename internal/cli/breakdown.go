package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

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

// sampleWait is how long `breakdown` waits for another process sampling the
// same film; sampling a long film takes a while.
const sampleWait = 15 * time.Minute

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
	// Changing lists the stretches between sampled frames where things
	// arrived on screen at more than one moment (see
	// analyze.ChangingStretches).
	Changing   []bd.Changing `json:"changing"`
	SceneCount int           `json:"sceneCount"`
	Scenes     []sceneItem   `json:"scenes"`
	// TitleCards are the film's title cards (text on a plain ground, held;
	// see analyze.TitleCards).
	TitleCards []analyze.TitleCard `json:"titleCards"`
	// EndCard is the film's end-card candidate: the last held picture that
	// isn't plain, with a still to look at (see analyze.EndCard); null when
	// the last picture doesn't hold.
	EndCard *bd.EndCandidate `json:"endCard"`
	// Sound is the measured sound section (see analyze.Sound).
	Sound *analyze.Sound `json:"sound"`
	// Palette is the measured colour palette (see analyze.Palette).
	Palette analyze.Palette `json:"palette"`
	Next    []string        `json:"next"`
}

// compactResult is `breakdown` on a film with no checked breakdown, without
// --full: what to do next and the measured overview. The frame list stays
// in the task file and sampled.json.
type compactResult struct {
	Key            filmKey             `json:"key"`
	Title          string              `json:"title"`
	State          string              `json:"state"` // "needs-writing"
	Video          videoFacts          `json:"video"`
	Folder         string              `json:"folder"`
	Task           string              `json:"task"`
	Draft          string              `json:"draft"`
	Sampled        string              `json:"sampled"`
	SummaryOpening string              `json:"summaryOpening"`
	SampledFrames  int                 `json:"sampledFrames"`
	SceneCount     int                 `json:"sceneCount"`
	Scenes         []compactScene      `json:"scenes"`
	TitleCards     []analyze.TitleCard `json:"titleCards"`
	EndCard        *bd.EndCandidate    `json:"endCard"`
	Unseen         []bd.Unseen         `json:"unseen"`
	Changing       []bd.Changing       `json:"changing"`
	Palette        []analyze.Colour    `json:"palette"` // the film's colours; per scene in the task file
	Sound          soundSummary        `json:"sound"`
	Next           []string            `json:"next"`
}

// compactScene is a scene with the number of frames sampled in it.
type compactScene struct {
	Index      int                  `json:"index"`
	Start      float64              `json:"start"`
	End        float64              `json:"end"`
	OpensWith  string               `json:"opensWith"`
	Transition *transition          `json:"transition"`
	Camera     []analyze.CameraMove `json:"camera"`
	Frames     int                  `json:"frames"`
}

// soundSummary is the measured sound without the hit list and method.
type soundSummary struct {
	HasAudio               bool              `json:"hasAudio"`
	Note                   string            `json:"note,omitempty"`
	IntegratedLoudnessLUFS *float64          `json:"integratedLoudnessLufs"`
	TruePeakDBTP           *float64          `json:"truePeakDbtp"`
	HitsDetected           int               `json:"hitsDetected"`
	Silences               []analyze.Silence `json:"silences"`
	Tempo                  analyze.Tempo     `json:"tempo"`
	SceneChangesOnHits     int               `json:"sceneChangesOnHits"`
}

func (p prepareResult) compact() compactResult {
	out := compactResult{
		Key: p.Key, Title: p.Title, State: p.State, Video: p.Video, Folder: p.Folder, Task: p.Task, Draft: p.Draft,
		Sampled: p.Sampled, SummaryOpening: p.SummaryOpening, SampledFrames: p.SampledFrames, SceneCount: p.SceneCount,
		Scenes: []compactScene{}, TitleCards: p.TitleCards, EndCard: p.EndCard, Unseen: p.Unseen, Changing: p.Changing, Palette: p.Palette.Colours, Next: p.Next,
	}
	for _, s := range p.Scenes {
		out.Scenes = append(out.Scenes, compactScene{Index: s.Index, Start: s.Start, End: s.End,
			OpensWith: s.OpensWith, Transition: s.Transition, Camera: s.Camera, Frames: len(s.Stills)})
	}
	if s := p.Sound; s != nil {
		out.Sound = soundSummary{HasAudio: s.HasAudio, Note: s.Note, IntegratedLoudnessLUFS: s.IntegratedLoudnessLUFS,
			TruePeakDBTP: s.TruePeakDBTP, HitsDetected: s.HitsDetected, Silences: s.Silences, Tempo: s.Tempo,
			SceneChangesOnHits: s.SceneChangesOnHits.Count}
	}
	return out
}

func runBreakdown(c *Ctx, args []string) (any, error) {
	words, opts, err := parseFlags(args, nil, []string{"full"})
	if err != nil {
		return nil, err
	}
	if len(words) != 1 {
		return nil, usagef("breakdown takes one film")
	}
	_, full := opts["full"]
	film, err := store.OpenFilm(words[0])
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
	res, err := prepare(c, film)
	switch {
	case err != nil:
		return nil, err
	case full:
		return res, nil
	}
	return res.compact(), nil
}

func prepare(c *Ctx, film store.Film) (*prepareResult, error) {
	// Progress notes before each step that can take a while on a long film.
	if _, err := os.Stat(film.Path("measure.json")); err != nil {
		c.Note("measuring %s: decoding every frame (kept for later runs)…", film.Video)
	}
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

	if _, err := os.Stat(film.Path("sound.json")); err != nil {
		c.Note("measuring the sound…")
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
		Frames:         absFrames(film, rec.Frames),
		Unseen:         rec.Unseen,
		Changing:       rec.Changing,
		SceneCount:     len(scenes),
		Sound:          sound,
		Palette:        m.Palette(scenes),
		TitleCards:     m.TitleCards(scenes),
		EndCard:        endCandidate(m, scenes, rec.Frames),
	}
	res.Scenes = sceneItems(m, scenes, res.Frames)
	task := bd.Task{
		Title: film.Title, Film: filmArg(film), Video: film.Video, Folder: film.Dir, Draft: res.Draft,
		Width: m.Info.Width, Height: m.Info.Height, FPS: m.Info.FPS, HasAudio: m.Info.HasAudio,
		Duration: res.Video.DurationSeconds, Opening: res.SummaryOpening,
		Frames: res.Frames, Unseen: res.Unseen, Changing: rec.Changing, Sound: res.Sound, Palette: &res.Palette, TitleCards: res.TitleCards,
		EndCard: res.EndCard, Arrivals: filmArrivals(film, m, scenes),
	}
	if len(res.Frames) > 0 {
		// Every still is scaled the same way: the first one gives their size.
		if task.StillWidth, task.StillHeight, err = jpegSize(res.Frames[0].Path); err != nil {
			return nil, err
		}
	}
	task.Scenes = taskScenes(res.Scenes)
	res.Next = bd.NextSteps(task.Film, res.Draft, task.Duration, closerRuns(m, task.Scenes, rec))
	if err := store.WriteFile(res.Task, []byte(task.Markdown())); err != nil {
		return nil, err
	}
	c.Note("%s: %d frames sampled, %d unseen stretches; task written to %s", film.Title, len(res.Frames), len(res.Unseen), res.Task)
	return &res, nil
}

// taskScenes are the scenes as the task file lists them.
func taskScenes(items []sceneItem) []bd.Scene {
	var out []bd.Scene
	for _, s := range items {
		sc := bd.Scene{Index: s.Index, Start: s.Start, End: s.End, OpensWith: s.OpensWith, Camera: s.Camera}
		if tr := s.Transition; tr != nil {
			sc.Transition = &bd.Transition{Kind: tr.Kind, From: tr.From, To: tr.To, Confidence: tr.Confidence, Evidence: tr.Evidence, Still: tr.Still}
		}
		out = append(out, sc)
	}
	return out
}

// closerRuns are the frames runs the task file's step 2 lists (see
// bd.CloserLooks), which frames --closer makes.
func closerRuns(m *analyze.Measure, scenes []bd.Scene, rec bd.Sampled) []bd.Closer {
	return bd.CloserLooks(round(m.Duration(), 3), m.Info.FPS, scenes, rec.Unseen, rec.Changing)
}

// filmArg is how later commands should name the film: a local file by its
// full path with forward slashes, which every shell passes on as written
// (Git Bash drops the backslashes of an unquoted Windows path).
func filmArg(f store.Film) string {
	if f.Kind == store.KindLocal {
		return filepath.ToSlash(f.Video)
	}
	return f.ID
}

// sample returns the film's sampled frames, from sampled.json while the
// source, the sampling and every still are unchanged, else by sampling and
// writing the stills afresh. The film's sampling is locked, so a process
// never removes or rewrites stills another is writing or about to hand out.
func sample(c *Ctx, film store.Film, m *analyze.Measure, scenes []analyze.Scene) (bd.Sampled, error) {
	unlock, err := store.Lock(film.Path(bd.SampledFile), sampleWait)
	if err != nil {
		return bd.Sampled{}, err
	}
	defer unlock()
	rec, ok, err := bd.ReadSampled(film)
	if err != nil {
		return bd.Sampled{}, err
	}
	if ok && rec.StillsThere(film) {
		c.Note("using the frames sampled before in %s", film.Path(bd.SampledDir))
		return rec, nil
	}

	stamp, err := film.StampFor(bd.SampledVersion)
	if err != nil {
		return bd.Sampled{}, err
	}
	c.Note("sampling frames: scoring every frame's sharpness and detail…")
	sharp, err := m.Detail(film)
	if err != nil {
		return bd.Sampled{}, err
	}
	picks := m.Sample(scenes, sharp)
	dir := film.Path(bd.SampledDir)
	if err := os.RemoveAll(dir); err != nil {
		return bd.Sampled{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return bd.Sampled{}, err
	}
	rec = bd.Sampled{Stamp: stamp, Frames: make([]store.SeenFrame, len(picks))}
	times := make([]float64, len(picks))
	for k, i := range picks {
		t := m.FrameSeconds(m.SourceFrameOf(i))
		times[k] = t
		rec.Frames[k] = store.SeenFrame{Seconds: t, Path: fmt.Sprintf("%s/%08.3f.jpg", bd.SampledDir, t)}
	}
	c.Note("writing %d sampled stills to %s…", len(picks), dir)
	if err := writeStills(film, m, picks, rec.Frames); err != nil {
		return bd.Sampled{}, err
	}
	rec.Unseen = []bd.Unseen{}
	for _, u := range analyze.UnseenStretches(times, round(m.Duration(), 3), scenes) {
		rec.Unseen = append(rec.Unseen, bd.Unseen{From: u.From, To: u.To, Scenes: u.Scenes})
	}
	rec.Changing = []bd.Changing{}
	for _, s := range m.ChangingStretches(picks, scenes) {
		rec.Changing = append(rec.Changing, bd.Changing{From: s.From, To: s.To, Scenes: s.Scenes})
	}
	if err := store.WriteJSON(film.Path(bd.SampledFile), rec); err != nil {
		return bd.Sampled{}, err
	}
	return rec, nil
}

// writeStills writes the picked analysis frames as 960 px JPEGs, a few
// ffmpeg processes at a time.
func writeStills(film store.Film, m *analyze.Measure, picks []int, frames []store.SeenFrame) error {
	src := make([]int, len(picks))
	for k, i := range picks {
		src[k] = m.SourceFrameOf(i)
	}
	if err := stillsAtOnce(film, m, src, frames); err != nil {
		return fmt.Errorf("sampled frame at %w", err)
	}
	return nil
}

// stillsAtOnce writes the film's frames ks (source frame indexes) to the
// stills frames (paths relative to the film folder) as 960 px JPEGs, a few
// ffmpeg processes at a time, each through a temporary file (another process
// may be reading the same still). An error names the still's seconds.
func stillsAtOnce(film store.Film, m *analyze.Measure, ks []int, frames []store.SeenFrame) error {
	jobs := make(chan int)
	errs := make([]error, len(ks))
	var wg sync.WaitGroup
	for range min(len(ks), max(1, runtime.NumCPU()/2), 6) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for k := range jobs {
				errs[k] = store.WriteVia(film.Path(filepath.FromSlash(frames[k].Path)), func(tmp string) error {
					return ff.Still(film.Video, m.SourceFPS(), ks[k], bd.FrameWidth, tmp)
				})
			}
		}()
	}
	for k := range ks {
		jobs <- k
	}
	close(jobs)
	wg.Wait()
	for k, err := range errs {
		if err != nil {
			return fmt.Errorf("%.3f s: %w", frames[k].Seconds, err)
		}
	}
	return nil
}
