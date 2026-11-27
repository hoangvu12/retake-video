package e2e

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type soundOut struct {
	HasAudio               *bool    `json:"hasAudio"`
	Note                   string   `json:"note"`
	IntegratedLoudnessLUFS *float64 `json:"integratedLoudnessLufs"`
	TruePeakDBTP           *float64 `json:"truePeakDbtp"`
	Hits                   []struct {
		Seconds  float64 `json:"seconds"`
		Strength float64 `json:"strength"`
	} `json:"hits"`
	Silences []struct {
		From    float64 `json:"from"`
		To      float64 `json:"to"`
		Seconds float64 `json:"seconds"`
	} `json:"silences"`
	Tempo *struct {
		BPM        *float64 `json:"bpm"`
		Confidence float64  `json:"confidence"`
	} `json:"tempo"`
	SceneChangesOnHits *struct {
		Count         int     `json:"count"`
		SceneChanges  int     `json:"sceneChanges"`
		WithinSeconds float64 `json:"withinSeconds"`
		Changes       []struct {
			Scene      int     `json:"scene"`
			Seconds    float64 `json:"seconds"`
			HitSeconds float64 `json:"hitSeconds"`
		} `json:"changes"`
	} `json:"sceneChangesOnHits"`
}

// soundOf prepares the film and returns its sound section, raw and decoded.
func soundOf(t *testing.T, e *testkit.Env, path string) (prepareOut, map[string]any, soundOut) {
	t.Helper()
	p := prepare(t, e, path)
	b, err := json.Marshal(p.Sound)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	var s soundOut
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		t.Fatalf("sound is %s, want an object", b)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return p, raw, s
}

func hitTimes(s soundOut) []float64 {
	var out []float64
	for _, h := range s.Hits {
		out = append(out, h.Seconds)
	}
	return out
}

func TestEveryToneBurstIsAHitAtItsTime(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmSound
	_, _, s := soundOf(t, e, f.Path(t))
	if s.HasAudio == nil || !*s.HasAudio {
		t.Fatalf("hasAudio %v, want true", s.HasAudio)
	}
	got := hitTimes(s)
	if len(got) != len(f.Hits) {
		t.Fatalf("hits %v, want %v", got, f.Hits)
	}
	for i, h := range f.Hits {
		if !near(got[i], h, 0.05) {
			t.Errorf("hit %d at %.3f s, want within 50 ms of %.3f", i, got[i], h)
		}
	}
	for _, h := range s.Hits {
		if h.Strength <= 0 || h.Strength > 1 {
			t.Errorf("hit at %.3f has strength %v, want in (0, 1]", h.Seconds, h.Strength)
		}
	}
	if s.IntegratedLoudnessLUFS == nil || *s.IntegratedLoudnessLUFS > -5 || *s.IntegratedLoudnessLUFS < -40 {
		t.Errorf("integrated loudness %v LUFS, want a measured value", s.IntegratedLoudnessLUFS)
	}
	// The bursts peak at 0.8 of full scale, about -2 dBTP.
	if s.TruePeakDBTP == nil || !near(*s.TruePeakDBTP, -1.9, 1) {
		t.Errorf("true peak %v dBTP, want about -1.9", s.TruePeakDBTP)
	}
}

func TestTheSilentGapIsASilence(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmSound
	_, _, s := soundOf(t, e, f.Path(t))
	want := f.Silences[0]
	if len(s.Silences) != 1 {
		t.Fatalf("silences %+v, want %.1f-%.1f", s.Silences, want.From, want.To)
	}
	got := s.Silences[0]
	if !near(got.From, want.From, 0.05) || !near(got.To, want.To, 0.05) || !near(got.Seconds, want.To-want.From, 0.1) {
		t.Errorf("silence %+v, want %.1f-%.1f", got, want.From, want.To)
	}
}

func TestACutOnABurstLandsOnAHit(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmSound
	_, _, s := soundOf(t, e, f.Path(t))
	c := s.SceneChangesOnHits
	if c == nil || c.Count != 1 || c.SceneChanges != 1 || c.WithinSeconds != 0.08 || len(c.Changes) != 1 {
		t.Fatalf("sceneChangesOnHits %+v, want the one cut, on a hit, within 0.08 s", c)
	}
	ch := c.Changes[0]
	if ch.Scene != 2 || !near(ch.Seconds, f.Cuts[0], f.Frame()) || !near(ch.HitSeconds, f.Cuts[0], 0.05) {
		t.Errorf("change %+v, want scene 2 at %.1f on the hit there", ch, f.Cuts[0])
	}
}

func TestIrregularHitsGiveNoTempo(t *testing.T) {
	e := testkit.New(t)
	_, _, s := soundOf(t, e, testkit.FilmSound.Path(t))
	if s.Tempo == nil || s.Tempo.BPM != nil || s.Tempo.Confidence < 0 || s.Tempo.Confidence >= 0.5 {
		t.Errorf("tempo %+v, want bpm null with a low confidence", s.Tempo)
	}
}

func TestASteadyBeatGivesItsTempoAndTheStrongestHitsOnly(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmBeat
	_, _, s := soundOf(t, e, f.Path(t))
	if s.Tempo == nil || s.Tempo.BPM == nil || !near(*s.Tempo.BPM, f.BPM, 2) || s.Tempo.Confidence < 0.5 || s.Tempo.Confidence > 1 {
		t.Fatalf("tempo %+v, want %.0f bpm with a high confidence", s.Tempo, f.BPM)
	}
	got := hitTimes(s)
	if len(got) != 12 || !slices.IsSorted(got) {
		t.Fatalf("hits %v, want the 12 strongest of %d, in time order", got, len(f.Hits))
	}
	for _, h := range got {
		if !slices.ContainsFunc(f.Hits, func(w float64) bool { return near(h, w, 0.05) }) {
			t.Errorf("hit at %.3f is not a burst", h)
		}
	}
	if c := s.SceneChangesOnHits; c == nil || c.Count != 1 {
		t.Errorf("sceneChangesOnHits %+v, want the cut at 4 s on a beat", c)
	}
}

func TestASilentTrackHasNoHits(t *testing.T) {
	e := testkit.New(t)
	f := testkit.FilmSilentTrack
	_, _, s := soundOf(t, e, f.Path(t))
	if s.HasAudio == nil || !*s.HasAudio {
		t.Fatalf("hasAudio %v, want true: the film has an audio stream", s.HasAudio)
	}
	if len(s.Hits) != 0 || s.Tempo == nil || s.Tempo.BPM != nil {
		t.Errorf("hits %v, tempo %+v: a silent track has no hits and no tempo", s.Hits, s.Tempo)
	}
	if len(s.Silences) != 1 || !near(s.Silences[0].From, 0, 0.05) || !near(s.Silences[0].To, f.Duration, 0.05) {
		t.Errorf("silences %+v, want the whole film", s.Silences)
	}
	if c := s.SceneChangesOnHits; c == nil || c.Count != 0 || c.SceneChanges != 1 {
		t.Errorf("sceneChangesOnHits %+v, want 0 of 1", c)
	}
	if s.Note == "" {
		t.Errorf("a silent track should say so in note")
	}
}

func TestAFilmWithoutAudioSaysSoAndNothingElse(t *testing.T) {
	e := testkit.New(t)
	p, raw, _ := soundOf(t, e, testkit.FilmNoAudio.Path(t))
	want := map[string]any{"hasAudio": false, "note": "The film has no audio stream."}
	if len(raw) != len(want) || raw["hasAudio"] != false || raw["note"] != want["note"] {
		t.Errorf("sound %v, want exactly %v", raw, want)
	}
	if task := readTask(t, p); !strings.Contains(task, "The film has no audio stream.") {
		t.Errorf("the task file should carry the sound section")
	}
}

func TestTheTaskFileCarriesTheMeasuredSound(t *testing.T) {
	e := testkit.New(t)
	p, _, _ := soundOf(t, e, testkit.FilmSound.Path(t))
	task := readTask(t, p)
	for _, s := range []string{"## Sound (measured)", `"integratedLoudnessLufs"`, `"hits"`, `"sceneChangesOnHits"`} {
		if !strings.Contains(task, s) {
			t.Errorf("task file lacks %q", s)
		}
	}
}

func TestSoundIsMeasuredOnceAndAgainWhenTheSourceChanges(t *testing.T) {
	e := testkit.New(t)
	film := filepath.Join(t.TempDir(), "film.mp4")
	copyFile(t, testkit.FilmSound.Path(t), film)
	p, _, first := soundOf(t, e, film)
	cache := filepath.Join(p.Folder, "sound.json")
	st, err := os.Stat(cache)
	if err != nil {
		t.Fatalf("sound.json: %v", err)
	}
	_, _, again := soundOf(t, e, film)
	if st2, _ := os.Stat(cache); !st2.ModTime().Equal(st.ModTime()) {
		t.Errorf("sound was measured again with the source unchanged")
	}
	if !slices.Equal(hitTimes(first), hitTimes(again)) {
		t.Errorf("hits changed between runs: %v then %v", hitTimes(first), hitTimes(again))
	}

	copyFile(t, testkit.FilmNoAudio.Path(t), film)
	_, _, changed := soundOf(t, e, film)
	if changed.HasAudio == nil || *changed.HasAudio {
		t.Errorf("after the source changed to a film without audio, hasAudio is %v", changed.HasAudio)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}
