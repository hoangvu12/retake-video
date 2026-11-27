package analyze

// EndHoldSeconds is how long the film's last picture must stand still to
// read as a held end card.
const EndHoldSeconds = 1.0

// EndHold finds where the film's last picture holds still: in the last scene
// that isn't one plain colour throughout (a black or blank ending is passed
// over), the longest run of frames that change by under settleCalm each
// (a frame-to-frame change of the whole picture, as when a transition has
// settled) and aren't plain. ok is false when that run is shorter than
// EndHoldSeconds.
func (m *Measure) EndHold(scenes []Scene) (from, to float64, ok bool) {
	for s := len(scenes) - 1; s >= 0; s-- {
		a := m.clamp(int(scenes[s].Start*m.FPS + 0.5))
		e := min(m.Frames, int(scenes[s].End*m.FPS+0.5))
		picture := false
		for i := a; i < e && !picture; i++ {
			picture = !m.plain(i)
		}
		if !picture {
			continue
		}
		best, bestA := 0, 0
		run, runA := 0, a
		for i := a; i < e; i++ {
			// Frame i holds when it isn't plain and the step into it is calm.
			still := !m.plain(i) && (i == a || m.Whole[i-1] < settleCalm)
			if !still {
				run = 0
				continue
			}
			if run == 0 {
				runA = i
			}
			run++
			if run > best {
				best, bestA = run, runA
			}
		}
		from, to = float64(bestA)/m.FPS, float64(bestA+best)/m.FPS
		return round3(from), round3(to), float64(best)/m.FPS >= EndHoldSeconds-1e-9
	}
	return 0, 0, false
}
