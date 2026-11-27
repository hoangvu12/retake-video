package analyze

import (
	"encoding/json"
	"math"
	"slices"
	"sort"

	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/store"
)

// soundVersion changes whenever the cached sound measurement changes
// meaning, so old caches are re-measured.
const soundVersion = 2

const soundFile = "sound.json"

// Sound measurement settings.
const (
	soundRate  = 22050 // mono PCM decode rate, Hz
	soundHop   = 220   // envelope step, samples (about 10 ms)
	soundWin   = 441   // RMS window, samples (20 ms)
	riseFrames = 2     // onset strength is the RMS rise over this many steps

	// SilenceFloorDBFS is the RMS level below which the mix counts as
	// silent; SilenceMinSeconds is the shortest silence reported.
	SilenceFloorDBFS  = -50.0
	SilenceMinSeconds = 0.3

	// MaxHits caps the hits listed, strongest first.
	MaxHits = 12
	// A hit must rise by at least hitMinRise (linear RMS, about -40 dBFS),
	// to at least hitMinRatio times the level it rose from (3 dB), and be
	// at least hitRelative of the film's strongest hit. Hits are at least
	// hitSpacing apart.
	hitMinRise  = 0.01
	hitMinRatio = 1.41
	hitRelative = 0.15
	hitSpacing  = 0.1

	// Tempo is searched between 60 and 200 BPM and reported only at or above
	// tempoMinConfidence.
	tempoMinBPM        = 60.0
	tempoMaxBPM        = 200.0
	tempoMinConfidence = 0.5
	// A beat needs tempoFullHits hits to count fully; with fewer, the
	// confidence is scaled by (hits-1)/(tempoFullHits-1).
	tempoFullHits = 8

	// HitTolerance is how close a scene change must be to a hit to count
	// as landing on it.
	HitTolerance = 0.08
)

// NoAudioNote is the whole sound section of a film without an audio stream.
const NoAudioNote = "The film has no audio stream."

// SilentNote is the note on a film whose audio stream never rises above the
// silence floor.
const SilentNote = "The audio stream is silent: no hits and no tempo."

// Sound is the measured sound section of a breakdown (ours, not part of
// posts.design's format). Measured from the mix with ffmpeg only; never
// written by the agent. All times are seconds of the film, 3 decimals.
//
// A film without an audio stream marshals as only
// {"hasAudio": false, "note": "The film has no audio stream."}.
type Sound struct {
	// HasAudio says whether the film has an audio stream.
	HasAudio bool `json:"hasAudio"`
	// Note says something plain about the sound when there is something to
	// say (no audio stream, a silent stream); omitted otherwise.
	Note string `json:"note,omitempty"`
	// IntegratedLoudnessLUFS is the EBU R128 integrated loudness of the
	// whole mix, in LUFS; null when the mix is too quiet to gate (silent).
	IntegratedLoudnessLUFS *float64 `json:"integratedLoudnessLufs"`
	// TruePeakDBTP is the EBU R128 true peak, in dBTP; null for digital
	// silence.
	TruePeakDBTP *float64 `json:"truePeakDbtp"`
	// Hits are the strongest onsets (sudden rises in level), at most
	// MaxHits, in time order.
	Hits []Hit `json:"hits"`
	// HitsDetected is how many onsets passed the hit tests, before the cap.
	HitsDetected int `json:"hitsDetected"`
	// Silences are stretches whose level stays below SilenceFloorDBFS for
	// at least SilenceMinSeconds.
	Silences []Silence `json:"silences"`
	// SilenceFloorDBFS is the level used for Silences, dBFS RMS.
	SilenceFloorDBFS float64 `json:"silenceFloorDbfs"`
	// Tempo is the estimated tempo.
	Tempo Tempo `json:"tempo"`
	// SceneChangesOnHits counts the scene changes that land on a hit.
	SceneChangesOnHits CutsOnHits `json:"sceneChangesOnHits"`
	// Method says how the section was measured.
	Method string `json:"method"`
}

// Hit is one onset.
type Hit struct {
	Seconds float64 `json:"seconds"`
	// Strength is the onset's level rise relative to the film's strongest
	// hit, 0-1 (1 = the strongest).
	Strength float64 `json:"strength"`
}

// Silence is one silent stretch, [From, To).
type Silence struct {
	From    float64 `json:"from"`
	To      float64 `json:"to"`
	Seconds float64 `json:"seconds"` // To - From, 2 decimals
}

// Tempo is a tempo estimate from the autocorrelation of the onset envelope.
type Tempo struct {
	// BPM is the beats per minute, 1 decimal; null when Confidence is
	// below 0.5 (no steady beat).
	BPM *float64 `json:"bpm"`
	// Confidence is 0-1: how strongly the onset envelope repeats at the
	// best lag (its normalised autocorrelation there), scaled down when
	// fewer than 8 hits were detected.
	Confidence float64 `json:"confidence"`
}

// CutsOnHits is the alignment of scene changes with hits.
type CutsOnHits struct {
	// Count is how many scene changes lie within WithinSeconds of a
	// detected hit (any of the HitsDetected, not only the listed ones).
	Count int `json:"count"`
	// SceneChanges is how many scene changes the film has (scenes - 1).
	SceneChanges int `json:"sceneChanges"`
	// WithinSeconds is the tolerance, 0.08.
	WithinSeconds float64 `json:"withinSeconds"`
	// Changes lists the scene changes that land on a hit.
	Changes []CutOnHit `json:"changes"`
}

// CutOnHit is one scene change on a hit.
type CutOnHit struct {
	// Scene is the index of the scene the change opens.
	Scene      int     `json:"scene"`
	Seconds    float64 `json:"seconds"`    // the scene change
	HitSeconds float64 `json:"hitSeconds"` // the nearest hit
}

const soundMethod = "ffmpeg ebur128 (integrated loudness, true peak); onsets from the rise of 20 ms RMS over mono 22.05 kHz PCM; " +
	"silences below -50 dBFS for 0.3 s or more; tempo from the autocorrelation of the onset envelope (60-200 BPM); " +
	"scene changes within 0.08 s of a hit."

// MarshalJSON writes only hasAudio and note for a film without audio.
func (s Sound) MarshalJSON() ([]byte, error) {
	if !s.HasAudio {
		return json.Marshal(struct {
			HasAudio bool   `json:"hasAudio"`
			Note     string `json:"note"`
		}{false, NoAudioNote})
	}
	type plain Sound
	return json.Marshal(plain(s))
}

// soundRecord is <film>/sound.json: the audio measurement, stamped with the
// source's fingerprint. Scene alignment isn't cached; it is worked out from
// the scenes on every call.
type soundRecord struct {
	Version  int       `json:"version"`
	Source   string    `json:"source"`
	HasAudio bool      `json:"hasAudio"`
	LUFS     *float64  `json:"integratedLoudnessLufs"`
	Peak     *float64  `json:"truePeakDbtp"`
	Onsets   []Hit     `json:"onsets"` // every detected hit, time order
	Silences []Silence `json:"silences"`
	Tempo    Tempo     `json:"tempo"`
	Silent   bool      `json:"silent"`
}

// SoundOf returns the film's measured sound section, from <film>/sound.json
// while the source is unchanged, else by measuring the mix (and caching it).
// Scene changes come from the film's measured scenes. This is what prepare
// and validate/finalize attach as `sound`.
func SoundOf(f store.Film) (*Sound, error) {
	m, _, err := Load(f)
	if err != nil {
		return nil, err
	}
	return m.Sound(f, m.Scenes())
}

// Sound is SoundOf for a film whose measurements and scenes are at hand.
func (m *Measure) Sound(f store.Film, scenes []Scene) (*Sound, error) {
	rec, err := loadSound(f, m)
	if err != nil {
		return nil, err
	}
	if !rec.HasAudio {
		return &Sound{HasAudio: false, Note: NoAudioNote}, nil
	}
	s := &Sound{
		HasAudio: true, IntegratedLoudnessLUFS: rec.LUFS, TruePeakDBTP: rec.Peak,
		Hits: strongest(rec.Onsets, MaxHits), HitsDetected: len(rec.Onsets),
		Silences: rec.Silences, SilenceFloorDBFS: SilenceFloorDBFS, Tempo: rec.Tempo,
		SceneChangesOnHits: alignCuts(scenes, rec.Onsets), Method: soundMethod,
	}
	if rec.Silent {
		s.Note = SilentNote
	}
	return s, nil
}

func loadSound(f store.Film, m *Measure) (soundRecord, error) {
	fp, err := f.Fingerprint()
	if err != nil {
		return soundRecord{}, err
	}
	var rec soundRecord
	if store.ReadJSON(f.Path(soundFile), &rec) == nil && rec.Version == soundVersion && rec.Source == fp {
		return rec, nil
	}
	rec, err = measureSound(f.Video, m.Info.HasAudio)
	if err != nil {
		return soundRecord{}, err
	}
	rec.Source = fp
	if err := store.WriteJSON(f.Path(soundFile), rec); err != nil {
		return soundRecord{}, err
	}
	return rec, nil
}

func measureSound(src string, hasAudio bool) (soundRecord, error) {
	rec := soundRecord{Version: soundVersion, HasAudio: hasAudio, Onsets: []Hit{}, Silences: []Silence{}}
	if !hasAudio {
		return rec, nil
	}
	lufs, peak, err := ff.Loudness(src)
	if err != nil {
		return soundRecord{}, err
	}
	// ebur128 reports -70 LUFS when every block is gated out, and -inf
	// dBTP for digital silence.
	if !math.IsInf(lufs, 0) && !math.IsNaN(lufs) && lufs > -70 {
		v := round1(lufs)
		rec.LUFS = &v
	}
	if !math.IsInf(peak, 0) && !math.IsNaN(peak) {
		v := round1(peak)
		rec.Peak = &v
	}
	pcm, err := ff.Audio(src, soundRate)
	if err != nil {
		return soundRecord{}, err
	}
	rms := rmsEnvelope(pcm)
	rec.Silences = silences(rms, float64(len(pcm))/soundRate)
	env := onsetEnvelope(rms)
	rec.Onsets = pickHits(rms, env)
	rec.Tempo = tempo(env, len(rec.Onsets))
	floor := math.Pow(10, SilenceFloorDBFS/20)
	rec.Silent = !slices.ContainsFunc(rms, func(v float64) bool { return v >= floor })
	return rec, nil
}

// rmsEnvelope is the RMS of a soundWin window every soundHop samples;
// value i covers samples [i*hop, i*hop+win).
func rmsEnvelope(pcm []float32) []float64 {
	if len(pcm) == 0 {
		return nil
	}
	n := (len(pcm)-1)/soundHop + 1
	out := make([]float64, n)
	for i := range out {
		a := i * soundHop
		b := min(len(pcm), a+soundWin)
		var e float64
		for _, v := range pcm[a:b] {
			e += float64(v) * float64(v)
		}
		out[i] = math.Sqrt(e / float64(b-a))
	}
	return out
}

// stepTime is the film time of envelope step i: the end of the window,
// where a rise that the window has just taken in begins.
func stepTime(i int) float64 { return float64(i*soundHop+soundWin) / soundRate }

// onsetEnvelope is the half-wave rectified RMS rise over riseFrames steps.
func onsetEnvelope(rms []float64) []float64 {
	env := make([]float64, len(rms))
	for i := riseFrames; i < len(rms); i++ {
		env[i] = max(0, rms[i]-rms[i-riseFrames])
	}
	return env
}

// pickHits finds the onsets: local peaks of the envelope that rise far
// enough, in time order, with strengths relative to the strongest.
func pickHits(rms, env []float64) []Hit {
	top := 0.0
	for _, v := range env {
		top = max(top, v)
	}
	if top < hitMinRise {
		return []Hit{}
	}
	half := int(math.Round(hitSpacing / 2 * soundRate / soundHop))
	hits := []Hit{}
	for i := riseFrames; i < len(env); i++ {
		v := env[i]
		if v < hitMinRise || v < hitRelative*top || rms[i] < hitMinRatio*rms[i-riseFrames] {
			continue
		}
		peak := true
		for j := max(0, i-half); j <= min(len(env)-1, i+half) && peak; j++ {
			// Ties go to the earlier step.
			peak = env[j] < v || (env[j] == v && j >= i)
		}
		if peak {
			// The rise began within the window that ends at step i-riseFrames+1.
			t := stepTime(i - riseFrames)
			hits = append(hits, Hit{Seconds: round3(t), Strength: math.Round(v/top*100) / 100})
		}
	}
	return hits
}

// strongest returns the n strongest hits, in time order.
func strongest(hits []Hit, n int) []Hit {
	out := slices.Clone(hits)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Strength > out[j].Strength })
	out = out[:min(n, len(out))]
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seconds < out[j].Seconds })
	if out == nil {
		out = []Hit{}
	}
	return out
}

// silences are the stretches whose RMS stays below the floor for at least
// SilenceMinSeconds.
func silences(rms []float64, dur float64) []Silence {
	floor := math.Pow(10, SilenceFloorDBFS/20)
	out := []Silence{}
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		// A window below the floor covers [i*hop, i*hop+win); a run of
		// them from step a to step b is silent from the middle of a's
		// window to the middle of b's, give or take half a window.
		from := float64(start*soundHop+soundWin/2) / soundRate
		to := float64((end-1)*soundHop+soundWin/2) / soundRate
		if start == 0 {
			from = 0
		}
		if end == len(rms) {
			to = dur
		}
		if to-from >= SilenceMinSeconds-1e-9 {
			out = append(out, Silence{From: round3(from), To: round3(to), Seconds: math.Round((to-from)*100) / 100})
		}
		start = -1
	}
	for i, v := range rms {
		if v < floor {
			if start < 0 {
				start = i
			}
		} else {
			flush(i)
		}
	}
	flush(len(rms))
	return out
}

// tempo estimates the beat from the autocorrelation of the onset envelope
// between 60 and 200 BPM, trusting it less when few hits carry it.
func tempo(env []float64, hits int) Tempo {
	n := len(env)
	if n == 0 {
		return Tempo{}
	}
	// Smooth over ±2 steps so slightly uneven onsets still line up.
	sm := make([]float64, n)
	kernel := []float64{1, 2, 3, 2, 1}
	for i := range sm {
		var s, w float64
		for k, c := range kernel {
			j := i + k - 2
			if j >= 0 && j < n {
				s += c * env[j]
				w += c
			}
		}
		sm[i] = s / w
	}
	var mean float64
	for _, v := range sm {
		mean += v
	}
	mean /= float64(n)
	for i := range sm {
		sm[i] -= mean
	}
	r := func(lag int) float64 {
		var s float64
		for i := 0; i+lag < n; i++ {
			s += sm[i] * sm[i+lag]
		}
		return s
	}
	r0 := r(0)
	if r0 <= 1e-12 {
		return Tempo{}
	}
	steps := float64(soundRate) / soundHop // envelope steps per second
	lo := int(math.Floor(60 / tempoMaxBPM * steps))
	hi := int(math.Ceil(60 / tempoMinBPM * steps))
	if hi >= n {
		return Tempo{}
	}
	best, bestR := 0, math.Inf(-1)
	rs := make([]float64, hi+2)
	for lag := lo - 1; lag <= hi+1; lag++ {
		rs[lag] = r(lag)
	}
	for lag := lo; lag <= hi; lag++ {
		if rs[lag] > bestR {
			best, bestR = lag, rs[lag]
		}
	}
	conf := math.Max(0, math.Min(1, bestR/r0))
	conf *= math.Max(0, math.Min(1, float64(hits-1)/(tempoFullHits-1)))
	t := Tempo{Confidence: math.Round(conf*100) / 100}
	if conf < tempoMinConfidence {
		return t
	}
	// Parabolic interpolation around the best lag.
	lag := float64(best)
	if a, b, c := rs[best-1], rs[best], rs[best+1]; a-2*b+c < 0 {
		lag += 0.5 * (a - c) / (a - 2*b + c)
	}
	bpm := math.Round(60*steps/lag*10) / 10
	t.BPM = &bpm
	return t
}

// alignCuts finds the scene changes within HitTolerance of a hit.
func alignCuts(scenes []Scene, hits []Hit) CutsOnHits {
	out := CutsOnHits{WithinSeconds: HitTolerance, Changes: []CutOnHit{}}
	for _, sc := range scenes {
		if sc.Index <= 1 {
			continue
		}
		out.SceneChanges++
		best, bestD := 0.0, math.Inf(1)
		for _, h := range hits {
			if d := math.Abs(h.Seconds - sc.Start); d < bestD {
				best, bestD = h.Seconds, d
			}
		}
		if bestD <= HitTolerance+1e-9 {
			out.Count++
			out.Changes = append(out.Changes, CutOnHit{Scene: sc.Index, Seconds: round3(sc.Start), HitSeconds: best})
		}
	}
	return out
}

func round1(x float64) float64 { return math.Round(x*10) / 10 }
func round3(x float64) float64 { return math.Round(x*1000) / 1000 }
