package testkit

import (
	"math"
	"slices"
	"testing"

	"github.com/hoangvu12/retake-video/internal/ff"
)

func TestMain(m *testing.M) { Main(m) }

// These tests prove each fixture film holds what it claims, at the claimed
// times, within one frame. They measure the files with ffmpeg directly.

const (
	w, h      = 64, 36
	cutLevel  = 0.08 // mean frame-to-frame change (0..1) that only a cut reaches
	stillDiff = 0.002
)

type measured struct {
	film   Film
	frames [][]byte
	diff   []float64 // diff[i] is the change from frame i-1 to frame i
}

func measure(t *testing.T, f Film) measured {
	t.Helper()
	p := f.Path(t)
	info, err := ff.Probe(p)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(info.Duration-f.Duration) > 0.05 || info.FPS != f.FPS || info.HasAudio != f.HasAudio {
		t.Fatalf("%s probes as %+v, want %.2fs at %v fps, audio %v", f.Name, info, f.Duration, f.FPS, f.HasAudio)
	}
	frames, err := ff.Frames(p, w, h, 1)
	if err != nil {
		t.Fatal(err)
	}
	if want := int(math.Round(f.Duration * f.FPS)); len(frames) != want {
		t.Fatalf("%s has %d frames, want %d", f.Name, len(frames), want)
	}
	m := measured{film: f, frames: frames, diff: make([]float64, len(frames))}
	for i := 1; i < len(frames); i++ {
		m.diff[i] = meanAbs(frames[i-1], frames[i])
	}
	return m
}

func meanAbs(a, b []byte) float64 {
	s := 0
	for i := range a {
		d := int(a[i]) - int(b[i])
		if d < 0 {
			d = -d
		}
		s += d
	}
	return float64(s) / float64(len(a)) / 255
}

func brightness(f []byte) float64 {
	s := 0
	for _, v := range f {
		s += int(v)
	}
	return float64(s) / float64(len(f)) / 255
}

func (m measured) frame(t float64) int { return int(math.Round(t * m.film.FPS)) }

// hardChanges are the frame indexes where the picture changes like a cut,
// outside whips and camera moves (whose every frame can change that much).
func (m measured) hardChanges() []int {
	var out []int
	for i, d := range m.diff {
		inWhip := false
		for _, s := range slices.Concat(m.film.Whips, m.film.Slides, m.film.Wipes, m.film.Pushes, m.film.Pulls, m.film.Moves) {
			inWhip = inWhip || i > m.frame(s.From) && i <= m.frame(s.To)
		}
		if d > cutLevel && !inWhip {
			out = append(out, i)
		}
	}
	return out
}

func near(i, want int) bool { return i >= want-1 && i <= want+1 }

func expectHardChanges(t *testing.T, m measured, times ...float64) {
	t.Helper()
	got := m.hardChanges()
	if len(got) != len(times) {
		t.Fatalf("%s: hard changes at frames %v, want at %v s", m.film.Name, got, times)
	}
	for i, tm := range times {
		if !near(got[i], m.frame(tm)) {
			t.Errorf("%s: hard change at frame %d, want %.2fs (frame %d)", m.film.Name, got[i], tm, m.frame(tm))
		}
	}
}

func TestEveryFilmHasItsCutsAtTheKnownTimes(t *testing.T) {
	for _, f := range Films() {
		t.Run(f.Name, func(t *testing.T) {
			t.Parallel()
			m := measure(t, f)
			// A cut inside a move changes part of the frame (see
			// TestACutInsideAMoveChangesPartOfThePictureInOneFrame).
			times := slices.DeleteFunc(slices.Clone(f.Cuts), func(c float64) bool { return slices.Contains(f.MoveCuts, c) })
			for _, s := range f.Flashes { // a flash is two hard changes, folded later
				times = append(times, s.From, s.To)
			}
			slices.Sort(times)
			expectHardChanges(t, m, times...)
		})
	}
}

func TestFadeBlendsBetweenItsEnds(t *testing.T) {
	m := measure(t, FilmFade)
	s := FilmFade.Fades[0]
	before, mid, after := m.frames[m.frame(s.From)-1], m.frames[m.frame((s.From+s.To)/2)], m.frames[m.frame(s.To)]
	ends := meanAbs(before, after)
	if ends < 0.15 || meanAbs(before, mid) < ends/4 || meanAbs(mid, after) < ends/4 {
		t.Fatalf("fade does not blend: ends %.3f, before-mid %.3f, mid-after %.3f", ends, meanAbs(before, mid), meanAbs(mid, after))
	}
	// Outside the fade the picture keeps moving only a little.
	for i := m.frame(s.To) + 1; i < len(m.diff); i++ {
		if m.diff[i] > cutLevel/2 {
			t.Fatalf("change %.3f at frame %d after the fade", m.diff[i], i)
		}
	}
}

func TestWhipAndSlideMoveFastOnlyWithinTheirSpans(t *testing.T) {
	for _, f := range []Film{FilmWhip, FilmSlide} {
		t.Run(f.Name, func(t *testing.T) {
			m := measure(t, f)
			s := slices.Concat(f.Whips, f.Slides)[0]
			from, to := m.frame(s.From), m.frame(s.To)
			if d := meanAbs(m.frames[from-1], m.frames[to]); d < 0.15 {
				t.Fatalf("pictures before and after the move differ by only %.3f", d)
			}
			slowest := 1.0
			for i := from + 1; i <= to; i++ {
				slowest = min(slowest, m.diff[i])
			}
			// The shots either side keep panning, but far slower than the move.
			for i := 1; i < len(m.diff); i++ {
				if (i <= from || i > to) && (m.diff[i] < stillDiff || m.diff[i] > slowest/2.5) {
					t.Errorf("frame %d outside the move moves %.3f; its frames move at least %.3f", i, m.diff[i], slowest)
				}
			}
		})
	}
}

// The whip's middle frames are smeared along the move: their horizontal
// detail falls far more than the slide's, which stays sharp.
func TestTheWhipBlursAlongItsMoveAndTheSlideDoesNot(t *testing.T) {
	sharpX := func(f []byte) float64 { // mean |horizontal difference|
		s := 0
		for y := 0; y < h; y++ {
			for x := 1; x < w; x++ {
				d := int(f[y*w+x]) - int(f[y*w+x-1])
				s += max(d, -d)
			}
		}
		return float64(s) / (h * (w - 1))
	}
	mid := func(f Film) float64 {
		m := measure(t, f)
		s := slices.Concat(f.Whips, f.Slides)[0]
		return sharpX(m.frames[m.frame((s.From+s.To)/2)]) / sharpX(m.frames[m.frame(s.From)-2])
	}
	if w, s := mid(FilmWhip), mid(FilmSlide); w > 0.75*s {
		t.Fatalf("mid-move horizontal detail against the picture before: whip %.2f, slide %.2f; want the whip far blurrier", w, s)
	}
}

// A cut inside a move changes the middle of the picture in one frame, twice
// as much or more as the move changes it in the frames either side.
func TestACutInsideAMoveChangesPartOfThePictureInOneFrame(t *testing.T) {
	m := measure(t, FilmCutInMove)
	k := m.frame(FilmCutInMove.MoveCuts[0]) // the change into the cut frame
	if d := m.diff[k]; d < 2*max(m.diff[k-1], m.diff[k+1]) {
		t.Fatalf("change into the cut %.3f, either side %.3f %.3f: want a lone jump", d, m.diff[k-1], m.diff[k+1])
	}
}

func TestWhipIntoMoveLandsOnAShotMovingFasterThanTheOneItLeft(t *testing.T) {
	m := measure(t, FilmWhipIntoMove)
	s := FilmWhipIntoMove.Whips[0]
	from, to := m.frame(s.From), m.frame(s.To)
	if d := meanAbs(m.frames[from-1], m.frames[to]); d < 0.15 {
		t.Fatalf("pictures before and after the whip differ by only %.3f", d)
	}
	for i := 1; i < from; i++ {
		if m.diff[i] > stillDiff {
			t.Fatalf("frame %d before the whip moves %.4f; the first shot holds still", i, m.diff[i])
		}
	}
	slowest := 1.0
	for i := from + 1; i <= to; i++ {
		slowest = min(slowest, m.diff[i])
	}
	for i := to + 1; i < len(m.diff); i++ {
		if m.diff[i] < 10*stillDiff || m.diff[i] > slowest/2 {
			t.Errorf("frame %d after the whip moves %.3f; want a steady pan, at most half the whip's %.3f", i, m.diff[i], slowest)
		}
	}
}

// The pan moves fast at times, holds still between its moves, and never
// shows a plain frame: it stays on the wall.
func TestPanMovesFastAndHoldsOverOnePicture(t *testing.T) {
	m := measure(t, FilmPan)
	fastest, still := 0.0, 0
	for i := 1; i < len(m.diff); i++ {
		fastest = max(fastest, m.diff[i])
		if m.diff[i] < stillDiff {
			still++
		}
	}
	if fastest < cutLevel {
		t.Errorf("the pan's fastest frame changes %.3f; want a whip-fast move, over %.3f", fastest, cutLevel)
	}
	if still < 25 {
		t.Errorf("the pan holds still for %d frames; want it to hold between moves", still)
	}
	if d := meanAbs(m.frames[0], m.frames[len(m.frames)-1]); d < 0.15 {
		t.Errorf("first and last frames differ by only %.3f; the camera should travel far", d)
	}
}

// The dip fades both framings through a plain ground that holds between.
func TestDipPassesThroughAPlainGround(t *testing.T) {
	m := measure(t, FilmDip)
	s := FilmDip.Fades[0]
	mid := m.frames[m.frame((s.From+s.To)/2)]
	lo, hi := byte(255), byte(0)
	for _, v := range mid {
		lo, hi = min(lo, v), max(hi, v)
	}
	if hi-lo > 4 {
		t.Errorf("mid-dip frame spans %d..%d, want plain", lo, hi)
	}
	if d := meanAbs(m.frames[m.frame(s.From)-1], m.frames[m.frame(s.To)]); d < 0.05 {
		t.Errorf("framings either side differ by only %.3f", d)
	}
}

func TestToBlackLeavesOnlyBlack(t *testing.T) {
	m := measure(t, FilmToBlack)
	k := m.frame(FilmToBlack.Blackouts[0])
	if m.diff[k] > cutLevel/4 {
		t.Fatalf("going to black changes %.3f of the picture, near a cut's frame change", m.diff[k])
	}
	if b := brightness(m.frames[k-1]); b == 0 || b > 0.05 {
		t.Errorf("frame before the blackout has brightness %.3f, want a small bright thing on black", b)
	}
	for i := k; i < len(m.frames); i++ {
		if b := brightness(m.frames[i]); b > 0.01 {
			t.Fatalf("frame %d after the blackout has brightness %.3f", i, b)
		}
	}
}

func TestOverlayAppearsAtItsTimeWithoutACut(t *testing.T) {
	m := measure(t, FilmOverlay)
	s := FilmOverlay.Overlays[0]
	k := m.frame(s.From)
	// The text sits in the bottom band: near-white pixels appear there at k.
	white := func(f []byte) int {
		n := 0
		for _, v := range f[w*(h*3/4):] {
			if v > 230 {
				n++
			}
		}
		return n
	}
	for i := k - 3; i < k+3; i++ {
		if shown := white(m.frames[i]) > 10; shown != (i >= k) {
			t.Errorf("frame %d: %d white pixels in the text band, overlay from frame %d", i, white(m.frames[i]), k)
		}
	}
	if m.diff[k] > cutLevel {
		t.Fatalf("overlay changes %.3f of the picture, as much as a cut", m.diff[k])
	}
}

func TestFlashIsWhiteForItsSpanOnly(t *testing.T) {
	m := measure(t, FilmFlash)
	s := FilmFlash.Flashes[0]
	if s.To-s.From >= 0.5 {
		t.Fatalf("flash lasts %.2fs, want under half a second", s.To-s.From)
	}
	for i := m.frame(s.From) - 2; i < m.frame(s.To)+2; i++ {
		inside := i >= m.frame(s.From) && i < m.frame(s.To)
		if b := brightness(m.frames[i]); inside != (b > 0.95) {
			t.Errorf("frame %d brightness %.2f, inside flash %v", i, b, inside)
		}
	}
}

func TestStaticStretchDoesNotMove(t *testing.T) {
	m := measure(t, FilmStatic)
	s := FilmStatic.Static[0]
	if s.To-s.From <= 2 {
		t.Fatalf("static stretch %.2fs must exceed 2s to be unseen", s.To-s.From)
	}
	for i := m.frame(s.From) + 1; i < m.frame(s.To); i++ {
		if m.diff[i] > stillDiff {
			t.Fatalf("frame %d moves by %.4f inside the static stretch", i, m.diff[i])
		}
	}
}

func TestRevealsAreSmallTextOnAStillGround(t *testing.T) {
	for _, f := range []Film{FilmTitleCard, FilmEndCard} {
		m := measure(t, f)
		for _, s := range f.Reveals {
			from, to := m.frame(s.From), m.frame(s.To)
			before, after := m.frames[from-1], m.frames[to+1]
			// Small: the whole picture's mean moves under 3/255.
			if d := meanAbs(before, after); d >= 3.0/255 || d == 0 {
				t.Errorf("%s: reveal at %.2f s moves the mean by %.4f, want above 0 and under %.4f", f.Name, s.From, d, 3.0/255)
			}
			// But some pixels change a lot.
			most := 0
			for i := range before {
				most = max(most, abs(int(after[i])-int(before[i])))
			}
			if most < 60 {
				t.Errorf("%s: reveal at %.2f s changes no pixel by more than %d", f.Name, s.From, most)
			}
			// The ground holds still before the text starts and after it is in.
			for i := from - 10; i < from; i++ {
				if m.diff[i] > stillDiff {
					t.Errorf("%s: frame %d moves %.4f before the reveal", f.Name, i, m.diff[i])
				}
			}
			for i := to + 2; i < min(len(m.diff), to+12); i++ {
				if m.diff[i] > stillDiff {
					t.Errorf("%s: frame %d moves %.4f after the reveal", f.Name, i, m.diff[i])
				}
			}
		}
	}
}

// changesAt lists the frames in [from, to) that differ from the frame before.
func (m measured) changesAt(from, to int) []int {
	var out []int
	for i := from; i < to; i++ {
		if m.diff[i] > stillDiff/4 {
			out = append(out, i)
		}
	}
	return out
}

func TestBlipShowsOnlyForItsFrames(t *testing.T) {
	m := measure(t, FilmBlip)
	s := FilmBlip.Blips[0]
	from, to := m.frame(s.From), m.frame(s.To)
	if s.To-s.From >= 0.2 {
		t.Fatalf("blip lasts %.2f s, want under 0.2 s", s.To-s.From)
	}
	if d := meanAbs(m.frames[from-1], m.frames[to]); d > stillDiff {
		t.Errorf("the picture before the blip and after it differ by %.4f", d)
	}
	if d := meanAbs(m.frames[from-1], m.frames[from]); d < stillDiff*2 {
		t.Errorf("the blip changes the picture by only %.4f", d)
	}
	if got, want := m.changesAt(m.frame(1), m.frame(3.99)), []int{from, to}; !slices.Equal(got, want) {
		t.Errorf("the card changes at frames %v, want only %v as the blip comes and goes", got, want)
	}
}

func TestTypingAddsALetterAtATimeThenHolds(t *testing.T) {
	m := measure(t, FilmTyping)
	s := FilmTyping.Reveals[0]
	from, to := m.frame(s.From), m.frame(s.To)
	// "Control your computer": 19 letters and two spaces, a letter every
	// other frame. At this size a thin letter can fall under the still level,
	// so count most of them.
	got := m.changesAt(m.frame(FilmTyping.Cuts[0])+1, m.frame(FilmTyping.Cuts[1]-0.01))
	if len(got) < 15 || got[0] != from || got[len(got)-1] > to {
		t.Errorf("the card changes at frames %v, want a letter every other frame from %d to %d", got, from, to)
	}
	most := 0
	for i := range m.frames[to] {
		most = max(most, abs(int(m.frames[to][i])-int(m.frames[to-1][i])))
	}
	if most < 30 {
		t.Errorf("the last letter changes no pixel by more than %d", most)
	}
}

func TestBuildAddsOneSquareAtATime(t *testing.T) {
	m := measure(t, FilmBuild)
	s := FilmBuild.Builds[0]
	var want []int
	for k := 0; k < 6; k++ {
		want = append(want, m.frame(s.From+float64(k)*0.2))
	}
	if got := m.changesAt(1, len(m.diff)); !slices.Equal(got, want) || want[5] != m.frame(s.To) {
		t.Errorf("the card changes at frames %v, want %v", got, want)
	}
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func TestSoundHasHitsAndASilentGap(t *testing.T) {
	const sr = 8000
	a, err := ff.Audio(FilmSound.Path(t), sr)
	if err != nil {
		t.Fatal(err)
	}
	// Onsets: 10 ms windows whose RMS jumps above 0.3.
	const win = sr / 100
	var onsets []float64
	loud := false
	for i := 0; i+win <= len(a); i += win {
		var e float64
		for _, v := range a[i : i+win] {
			e += float64(v) * float64(v)
		}
		now := math.Sqrt(e/win) > 0.3
		if now && !loud {
			onsets = append(onsets, float64(i)/sr)
		}
		loud = now
	}
	if len(onsets) != len(FilmSound.Hits) {
		t.Fatalf("onsets %v, want %v", onsets, FilmSound.Hits)
	}
	for i, h := range FilmSound.Hits {
		if math.Abs(onsets[i]-h) > 1/FilmSound.FPS {
			t.Errorf("hit at %.3fs, want %.3fs", onsets[i], h)
		}
	}
	for _, s := range FilmSound.Silences {
		for i := int((s.From + 0.02) * sr); i < int((s.To-0.02)*sr); i++ {
			if math.Abs(float64(a[i])) > 1e-3 {
				t.Fatalf("sample %.3fs is %.4f inside the silence %+v", float64(i)/sr, a[i], s)
			}
		}
		if before := a[int((s.From-0.05)*sr)]; before == 0 {
			t.Errorf("no sound just before the silence")
		}
	}
}
