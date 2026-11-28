package testkit

import (
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// Span is a stretch of a film, in seconds: [From, To).
type Span struct{ From, To float64 }

// Film is a fixture film generated with ffmpeg, with the times of everything
// in it known exactly. All films but FilmSquare are 320x180, and all but
// FilmCounter (24 fps) run at 25 fps, so one frame is 0.04 s;
// assert with a one-frame tolerance (Film.Frame).
type Film struct {
	Name     string
	Duration float64
	FPS      float64
	HasAudio bool
	// Cuts are the hard cuts a viewer would call scene changes.
	Cuts []float64
	// Fades are cross-fade transitions from one picture to another.
	Fades []Span
	// Whips are fast moves from one picture to the next with strong motion
	// blur along the move; the new picture has settled at To.
	Whips []Span
	// Slides are moves from one picture to the next with no blur (the new
	// picture slides in over a few frames); it has settled at To.
	Slides []Span
	// Pushes are zooms into the next picture; it has settled at To.
	Pushes []Span
	// Pulls are pull-backs onto the next picture; it has settled at To.
	Pulls []Span
	// Wipes are changes from one picture to the next that no kind of
	// transition describes (a radial wipe); the new picture is in at To.
	Wipes []Span
	// MoveCuts are cuts inside a camera move: part of the picture changes in
	// one frame while the move runs on. They are also in Cuts.
	MoveCuts []float64
	// Blackouts are cuts to black held to the end or for over half a
	// second, where what goes away is too small for a cut's frame change.
	// They are scene changes that open with a cut.
	Blackouts []float64
	// Overlays are text appearing over a running scene (not a scene change).
	Overlays []Span
	// Flashes are full-frame white flashes under half a second, which fold
	// into a neighbouring scene. Their edges are hard changes but not Cuts.
	Flashes []Span
	// Moves are camera moves within one picture (pans, push-ins, speed
	// changes): the picture keeps its content, so they are not scene changes.
	Moves []Span
	// Layers are stretches where part of the frame moves while a large part
	// holds still (a card wall sliding under a fixed headline): no camera
	// move. LayerHolds names where the still part is ("top").
	Layers     []Span
	LayerHolds string
	// Scales are scene changes where part of the frame changes scale while
	// the rest holds (a window shrinking away and the next growing from a
	// corner); the new picture has settled at To.
	Scales []Span
	// Graphics are stretches where graphics fade in on a plain ground: the
	// picture changes, but nothing moves.
	Graphics []Span
	// TitleCards are the times title cards (text on a plain ground, held)
	// come on screen.
	TitleCards []float64
	// Static are stretches where the picture does not move at all.
	Static []Span
	// Reveals are small text appearing on a still ground: it starts to show
	// at From and is fully in at To, and stays until the next cut or the end.
	Reveals []Span
	// Blips are short states: something shown for only a frame or a few
	// (under 0.2 s) on a held picture, gone at To.
	Blips []Span
	// Builds are small elements appearing one at a time on a held ground,
	// the first at From and the last at To, each faster than frames are
	// sampled.
	Builds []Span
	// Hits are the onsets of 0.1 s, 1 kHz tone bursts.
	Hits []float64
	// Silences are stretches of digital silence in the sound.
	Silences []Span
	// BPM is the steady tempo of the hits, 0 when they keep no tempo.
	BPM float64
	// Colours are the film's flat colours and the share of the film (by time
	// and area) each covers; SceneColours the same for each scene.
	Colours      []Colour
	SceneColours [][]Colour

	video string // filtergraph ending in [v]
	audio string // filtergraph ending in [a]; empty for no audio stream
}

// Colour is a colour as #rrggbb and the share (0 to 1) of the picture it
// covers.
type Colour struct {
	Hex   string
	Share float64
}

// Frame is the length of one frame in seconds: the assertion tolerance.
func (f Film) Frame() float64 { return 1 / f.FPS }

const (
	size = "s=320x180:r=25"
	// moving pattern, still pattern, still solid, still white
	moving = "testsrc2=" + size + ":d=%g"
	bars   = "smptebars=" + size + ":d=%g"
	solid  = "color=c=0x2050c0:" + size + ":d=%g"
	white  = "color=c=white:" + size + ":d=%g"
	black  = "color=c=black:" + size + ":d=%g"
	card   = "color=c=0x101418:" + size + ":d=%g" // a dark title card
)

// steady is a quiet constant tone, so a film has sound but no hits.
func steady(d float64) string {
	return fmt.Sprintf("sine=f=220:r=48000:d=%g,volume=0.2[a]", d)
}

// concat joins sources of one picture each, separated by hard changes.
func concat(srcs ...string) string {
	var b strings.Builder
	for i, s := range srcs {
		fmt.Fprintf(&b, "%s[s%d];", s, i)
	}
	for i := range srcs {
		fmt.Fprintf(&b, "[s%d]", i)
	}
	fmt.Fprintf(&b, "concat=n=%d:v=1:a=0[v]", len(srcs))
	return b.String()
}

func src(pattern string, d float64) string { return fmt.Sprintf(pattern, d) }

// The fixture films.
var (
	// FilmCuts: moving pattern, cut to a solid blue at 2 s, cut to bars at 4 s.
	FilmCuts = Film{
		Name: "cuts", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:  []float64{2, 4},
		video: concat(src(moving, 2), src(solid, 2), src(bars, 2)),
		audio: steady(6),
	}
	// FilmFade: moving pattern cross-fading into bars from 2.5 s to 3.5 s.
	FilmFade = Film{
		Name: "fade", Duration: 6, FPS: 25, HasAudio: true,
		Fades: []Span{{2.5, 3.5}},
		video: src(moving, 3.5) + "[x];" + src(bars, 3.5) + "[y];[x][y]xfade=transition=fade:duration=1:offset=2.5[v]",
		audio: steady(6),
	}
	// FilmWhip: a panning shot of the moving pattern whips (slides out to the
	// left, smeared along the move by strong horizontal motion blur) over
	// 0.3 s into panning bars, settled at 3.3 s. Both shots keep moving, as in
	// launch films, so the pictures either side never hold still.
	FilmWhip = Film{
		Name: "whip", Duration: 6, FPS: 25, HasAudio: true,
		Whips: []Span{{3, 3.3}},
		video: src(moving, 3.3) + ",scroll=h=0.02[x];" + src(bars, 3.3) + ",scroll=h=0.02[y];" +
			"[x][y]xfade=transition=slideleft:duration=0.3:offset=3,avgblur=sizeX=24:sizeY=1:enable='between(t,3.01,3.27)'[v]",
		audio: steady(6),
	}
	// FilmSlide: the same move as FilmWhip with no blur: the panning moving
	// pattern slides out to the left over 0.3 s as panning bars slide in,
	// settled at 3.3 s (as Codex's phone sliding up).
	FilmSlide = Film{
		Name: "slide", Duration: 6, FPS: 25, HasAudio: true,
		Slides: []Span{{3, 3.3}},
		video: src(moving, 3.3) + ",scroll=h=0.02[x];" + src(bars, 3.3) + ",scroll=h=0.02[y];" +
			"[x][y]xfade=transition=slideleft:duration=0.3:offset=3[v]",
		audio: steady(6),
	}
	// FilmRadial: still bars give way to the moving pattern by a radial
	// (clock) wipe over 2.6-3.0 s: no move, blur, blend or plain ground
	// explains it, so its kind is uncertain. It ends moving.
	FilmRadial = Film{
		Name: "radial", Duration: 6, FPS: 25, HasAudio: true,
		Wipes: []Span{{2.6, 3}},
		video: src(bars, 3) + "[x];" + src(moving, 3.4) + "[y];[x][y]xfade=transition=radial:duration=0.4:offset=2.6[v]",
		audio: steady(6),
	}
	// FilmPush: the camera pushes fast into a still wall of cards (zooming
	// 1.2x to 3.6x over 3.0-3.5 s) and over its last 0.3 s gives way to
	// still negated bars, settled at 3.5 s (a push into the next picture, as
	// Stampede's push-in at 15.25 s).
	FilmPush = Film{
		Name: "push", Duration: 6, FPS: 25, HasAudio: true,
		Pushes: []Span{{3, 3.5}},
		video: wall("p", 100) + ",zoompan=d=1:s=320x180:fps=25:z='1.2+2.4*" + ease(3, 3.5) + "'" +
			":x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2',trim=duration=3.5[x];" + src(bars, 2.8) + ",negate[y];" +
			"[x][y]xfade=transition=fade:duration=0.3:offset=3.2[v]",
		audio: steady(6),
	}
	// FilmPull: the camera pulls back fast from a still wall of cards
	// (zooming 3.6x to 1.2x over 3.0-3.5 s) and over its last 0.3 s gives way
	// to still negated bars, settled at 3.5 s (a pull-back onto the next
	// picture, as Codex's at 15.3 s).
	FilmPull = Film{
		Name: "pull", Duration: 6, FPS: 25, HasAudio: true,
		Pulls: []Span{{3, 3.5}},
		video: wall("p", 100) + ",zoompan=d=1:s=320x180:fps=25:z='3.6-2.4*" + ease(3, 3.5) + "'" +
			":x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2',trim=duration=3.5[x];" + src(bars, 2.8) + ",negate[y];" +
			"[x][y]xfade=transition=fade:duration=0.3:offset=3.2[v]",
		audio: steady(6),
	}
	// FilmCutInMove: the camera pulls back over the wall of cards (2.2x to
	// 1.1x over 2.6-3.8 s) and, half way, at 3.2 s, the middle of the picture
	// cuts to another one (a card of its own) while the pull-back runs on:
	// a cut inside a move, under half the frame (as Codex's phone screen
	// swapping mid pull-back at 40.67 s).
	FilmCutInMove = Film{
		Name: "cut-in-move", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:     []float64{3.2},
		MoveCuts: []float64{3.2},
		Moves:    []Span{{2.6, 3.8}},
		video: wall("a", 150) + ",zoompan=d=1:s=320x180:fps=25:z='2.2-1.1*" + ease(2.6, 3.8) + "'" +
			":x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2'[a];" +
			wall("b", 150) + ",drawbox=x=490:y=280:w=300:h=160:color=0xc02060:t=fill" +
			",drawbox=x=520:y=310:w=90:h=90:color=0x20e0a0:t=fill" +
			",zoompan=d=1:s=320x180:fps=25:z='2.2-1.1*" + ease(2.6, 3.8) + "'" +
			":x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2'[b];" +
			"[a][b]overlay=enable='gte(t,3.19)',trim=duration=6[v]",
		audio: steady(6),
	}
	// FilmWhipIntoMove: still bars whip (slide out to the left) over 0.3 s
	// into a panning shot of the moving pattern, settled at 3.3 s. The new
	// shot keeps moving much faster than the one it left, as when a whip
	// lands on a camera move (Stampede's light streak into the pull-back
	// from the globe at 7 s).
	FilmWhipIntoMove = Film{
		Name: "whip-into-move", Duration: 6, FPS: 25, HasAudio: true,
		Whips: []Span{{3, 3.3}},
		video: src(bars, 3.3) + "[x];" + src(moving, 3.3) + ",scroll=h=0.02[y];" +
			"[x][y]xfade=transition=slideleft:duration=0.3:offset=3[v]",
		audio: steady(6),
	}
	// FilmWhipChain: still bars whip over 0.3 s onto the negated moving
	// pattern, which holds for only 0.22 s before a second, 0.6 s whip lands
	// on still negated bars at 4.12 s. A picture held under half a second
	// between two whips is not a scene: it is one transition, settled where
	// the last whip lands (as Stampede's whip at 6.4 s into the light streak
	// that lands on the globe at 7.04 s, or a hand-held jerk before a pan).
	FilmWhipChain = Film{
		Name: "whip-chain", Duration: 6, FPS: 25, HasAudio: true,
		Whips: []Span{{3, 4.12}},
		video: src(bars, 3.3) + "[a0];" + src(moving, 1.12) + ",negate[b0];" +
			"[a0][b0]xfade=transition=slideleft:duration=0.3:offset=3[x];" +
			src(bars, 2.48) + ",negate[y];[x][y]xfade=transition=slideleft:duration=0.6:offset=3.52[v]",
		audio: steady(6),
	}
	// FilmPan: one big still picture (a frame of the moving pattern at
	// 1280x720) under a camera that moves and holds, as in a launch film
	// drifting over a wall of artwork (Timeless): it holds, pans right fast
	// (1-1.6 s), holds, pushes in while drifting (2.5-4.5 s, speeding up),
	// then pans down-left fast (4.5-5.1 s) and drifts to the end. Every
	// move stays on the same picture, so the film is one scene.
	FilmPan = Film{
		Name: "pan", Duration: 7, FPS: 25, HasAudio: true,
		Moves: []Span{{1, 1.6}, {2.5, 4.5}, {4.5, 5.1}, {5.1, 7}},
		video: wall("p", 175) + ",zoompan=d=1:s=320x180:fps=25" +
			":z='2+0.6*" + ease(2.5, 4.5) + "'" +
			":x='120+300*" + ease(1, 1.6) + "+60*" + ease(2.5, 4.5) + "-110*" + ease(4.5, 5.1) + "+40*" + ease(5.1, 7) + "'" +
			":y='80+40*" + ease(2.5, 4.5) + "+70*" + ease(4.5, 5.1) + "+20*" + ease(5.1, 7) + "'" +
			",trim=duration=7[v]",
		audio: steady(7),
	}
	// FilmDip: one framing of the wall fades out to its plain ground over
	// 2.0-2.4 s, the ground holds to 2.8 s, and a closer framing of the same
	// wall fades in over 2.8-3.2 s: a dissolve through the ground (Timeless
	// at 4.5 s and 12.6 s). It is one transition, where the new picture
	// settles, not a scene of ground, though both framings show the wall.
	FilmDip = Film{
		Name: "dip", Duration: 6, FPS: 25, HasAudio: true,
		Fades: []Span{{2, 3.2}},
		video: wall("a", 60) + ",zoompan=d=1:s=320x180:fps=25:z=2:x=100:y=60[a];" +
			"color=c=0xdde2e6:" + size + ":d=1.2[g];" +
			wall("b", 80) + ",zoompan=d=1:s=320x180:fps=25:z=2.6:x=200:y=120[b];" +
			"[a][g]xfade=transition=fade:duration=0.4:offset=2[ag];" +
			"[ag][b]xfade=transition=fade:duration=0.4:offset=2.8[v]",
		audio: steady(6),
	}
	// FilmToBlack: moving pattern, cut at 2 s to black with a small white
	// square on it, which goes away at 4 s, leaving black to the end. Going
	// to black is a scene change even when what goes away is small, as at
	// the end of Stampede (25.33 s), where the last ring of a logo vanishes.
	FilmToBlack = Film{
		Name: "to-black", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:      []float64{2},
		Blackouts: []float64{4},
		video:     concat(src(moving, 2), src(black, 2)+",drawbox=x=150:y=80:w=20:h=20:color=white:t=fill", src(black, 2)),
		audio:     steady(6),
	}
	// FilmOverlay: one moving shot; the word LAUNCH appears over it at 2 s.
	// The title is big, as in launch films: on its own frame it passes
	// posts.design's kit's one-frame spike tests, so only a coverage test
	// tells it from a cut.
	FilmOverlay = Film{
		Name: "overlay", Duration: 6, FPS: 25, HasAudio: true,
		Overlays: []Span{{2, 6}},
		video: src(moving, 6) + ",drawtext=fontfile=" + fontFile + ":text=LAUNCH:fontsize=72:fontcolor=white" +
			":x=(w-tw)/2:y=h-th-12:enable='gte(t,2)'[v]",
		audio: steady(6),
	}
	// FilmFlash: moving pattern, cut to bars at 2 s, a white flash 4.00-4.24 s
	// (6 frames), then the same bars to the end.
	FilmFlash = Film{
		Name: "flash", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:    []float64{2},
		Flashes: []Span{{4, 4.24}},
		video:   concat(src(moving, 2), src(bars, 2), src(white, 0.24), src(bars, 1.76)),
		audio:   steady(6),
	}
	// FilmStatic: moving pattern, cut at 1.5 s to still bars held for 5 s,
	// cut at 6.5 s back to the moving pattern.
	FilmStatic = Film{
		Name: "static", Duration: 8, FPS: 25, HasAudio: true,
		Cuts:   []float64{1.5, 6.5},
		Static: []Span{{1.5, 6.5}},
		video:  concat(src(moving, 1.5), src(bars, 5), src(moving, 1.5)),
		audio:  steady(8),
	}
	// FilmSound: faint noise with tone bursts at 0.5, 1.5, 3 and 5 s and
	// digital silence from 3.5 to 4.5 s; the picture cuts at 3 s, on a hit.
	FilmSound = Film{
		Name: "sound", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:     []float64{3},
		Hits:     []float64{0.5, 1.5, 3, 5},
		Silences: []Span{{3.5, 4.5}},
		video:    concat(src(moving, 3), src(solid, 3)),
		audio: "aevalsrc='if(between(t,3.5,4.5),0,0.02*(2*random(0)-1)+0.8*sin(2*PI*1000*t)*(" +
			"between(t,0.5,0.6)+between(t,1.5,1.6)+between(t,3,3.1)+between(t,5,5.1)))':s=48000:d=6[a]",
	}
	// FilmBeat: tone bursts every 0.5 s (120 BPM) from 0.5 s to 7.5 s over
	// faint noise; the picture cuts at 4 s, on a beat.
	FilmBeat = Film{
		Name: "beat", Duration: 8, FPS: 25, HasAudio: true,
		Cuts:  []float64{4},
		Hits:  beats(0.5, 7.5, 0.5),
		BPM:   120,
		video: concat(src(moving, 4), src(solid, 4)),
		audio: "aevalsrc='0.02*(2*random(0)-1)+0.8*sin(2*PI*1000*t)*lt(mod(t,0.5),0.1)*gte(t,0.5)':s=48000:d=8[a]",
	}
	// FilmSilentTrack: moving pattern cut to bars at 2 s, with an audio
	// stream of digital silence.
	FilmSilentTrack = Film{
		Name: "silent-track", Duration: 4, FPS: 25, HasAudio: true,
		Cuts:     []float64{2},
		Silences: []Span{{0, 4}},
		video:    concat(src(moving, 2), src(bars, 2)),
		audio:    "anullsrc=r=48000:cl=mono:d=4[a]",
	}
	// FilmTitleCard: a still dark card where the title "Ship faster." fades
	// in from 0.6 s to 1.0 s, then a cut at 4 s to the moving pattern. The
	// title is small: it moves the whole picture's mean by under 3/255.
	FilmTitleCard = Film{
		Name: "title-card", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:    []float64{4},
		Reveals: []Span{{0.6, 1.0}},
		video: concat(src(card, 4)+",drawtext=fontfile="+fontFile+":text='Ship faster.':fontsize=20:fontcolor=white"+
			":x=(w-tw)/2:y=(h-th)/2:alpha='clip((t-0.6)/0.4,0,1)'", src(moving, 2)),
		audio: steady(6),
	}
	// FilmEndCard: the moving pattern, cut at 3 s to a still end card with
	// the name ACME on it; its small link acme.dev appears at 7.0 s.
	FilmEndCard = Film{
		Name: "end-card", Duration: 9, FPS: 25, HasAudio: true,
		Cuts:    []float64{3},
		Reveals: []Span{{7, 7}},
		video: concat(src(moving, 3), src(card, 6)+
			",drawtext=fontfile="+fontFile+":text=ACME:fontsize=48:fontcolor=white:x=(w-tw)/2:y=50"+
			",drawtext=fontfile="+fontFile+":text=acme.dev:fontsize=12:fontcolor=white:x=(w-tw)/2:y=130:enable='gte(t,4)'"),
		audio: steady(9),
	}
	// FilmBlip: a still dark card where a thin box flashes up around its
	// middle for two frames, 3.80-3.88 s, just before a cut at 4 s to the
	// moving pattern (as Stampede's brackets at 17.54 s before its 17.71 s
	// cut).
	FilmBlip = Film{
		Name: "blip", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:  []float64{4},
		Blips: []Span{{3.8, 3.88}},
		video: concat(src(card, 4)+",drawbox=x=90:y=50:w=140:h=80:color=white:t=2:enable='between(t,3.79,3.87)'", src(moving, 2)),
		audio: steady(6),
	}
	// FilmLastState: a still dark card with a big white box outline whose
	// box snaps small for the last four frames, 3.84-4.00 s, ended by a cut
	// at 4 s to the moving pattern (as Stampede's ring shrinking just before
	// its 25.33 s cut): a state that never comes back, so it is no short
	// state, and too close to the cut for a frame kept 0.4 s from the next.
	FilmLastState = Film{
		Name: "last-state", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:  []float64{4},
		Blips: []Span{{3.84, 4}},
		video: concat(src(card, 4)+",drawbox=x=60:y=30:w=200:h=120:color=white:t=4:enable='lt(t,3.83)'"+
			",drawbox=x=140:y=75:w=40:h=30:color=white:t=4:enable='gte(t,3.83)'", src(moving, 2)),
		audio: steady(6),
	}
	// FilmTyping: the moving pattern, cut at 2 s to a still dark card where
	// the title "Control your computer" types on as it opens, a letter every
	// 0.08 s from 2.04 s, fully in at 3.64 s (under 2 s after the cut, so no
	// frame is needed mid-word to keep the card seen), held until a cut at
	// 4.5 s back to the moving pattern, which takes most of the frames (as
	// Codex's typed titles between its screen demos).
	FilmTyping = Film{
		Name: "typing", Duration: 9, FPS: 25, HasAudio: true,
		Cuts:    []float64{2, 4.5},
		Reveals: []Span{{2.04, 3.64}},
		video:   concat(src(moving, 2), src(card, 2.5)+typed("Control your computer", 0.04, 0.08), src(moving, 4.5)),
		audio:   steady(9),
	}
	// FilmDriftTyping: the camera drifts slowly over the wall of cards (as
	// Timeless does) while a small line, "Everyone deserves type", types on
	// in a white field at the bottom, a letter every 0.08 s from 1.5 s,
	// fully in at 3.26 s, held to the end.
	FilmDriftTyping = Film{
		Name: "drift-typing", Duration: 6, FPS: 25, HasAudio: true,
		Reveals: []Span{{1.5, 3.26}},
		Moves:   []Span{{0, 6}},
		video: wall("d", 150) + ",zoompan=d=1:s=320x180:fps=25:z=2:x='300+8*in/25':y='150+3*in/25'" +
			",drawbox=x=30:y=140:w=200:h=24:color=white:t=fill" + typedAt("Everyone deserves type", 1.5, 0.08, 36, 145, 14, "black") +
			",trim=duration=6[v]",
		audio: steady(6),
	}
	// FilmTurn: a small patterned square (a frame of the test pattern)
	// turning slowly and smoothly on a still dark card, as a globe turns: it
	// changes all the time, but nothing arrives.
	FilmTurn = Film{
		Name: "turn", Duration: 6, FPS: 25, HasAudio: true,
		video: src(card, 6) + "[g];testsrc=s=90x90:r=25:d=0.04,loop=loop=149:size=1,setpts=N/25/TB" +
			",rotate=a='0.5*t':c=0x101418:ow=130:oh=130[s];[g][s]overlay=95:25:shortest=1[v]",
		audio: steady(6),
	}
	// FilmPulse: a white ring on a still dark card growing and shrinking
	// smoothly, a beat every 1.2 s, as a logo pulses: it changes all the
	// time, but nothing arrives.
	FilmPulse = Film{
		Name: "pulse", Duration: 6, FPS: 25, HasAudio: true,
		video: "color=c=0x101418:" + size + ":d=6,format=gray" +
			",geq=lum='if(lt(abs(hypot(X-160,Y-90)-(34+14*sin(2*PI*T/1.2))),2.5),230,20)',format=yuv420p[v]",
		audio: steady(6),
	}
	// FilmBuild: a still dark card where six small squares appear one at a
	// time, 0.2 s apart, from 2.0 to 3.0 s, then hold to the end.
	FilmBuild = Film{
		Name: "build", Duration: 6, FPS: 25, HasAudio: true,
		Builds: []Span{{2, 3}},
		video:  src(card, 6) + squares(6, 2, 0.2) + "[v]",
		audio:  steady(6),
	}
	// FilmColours: solid red (#d03020) for 3 s, then a cut to solid blue
	// (#2050c0) whose top-left quarter is a white box, for 3 s. By time and
	// area the film is half red, 3/8 blue and 1/8 white.
	FilmColours = Film{
		Name: "colours", Duration: 6, FPS: 25, HasAudio: true,
		Cuts:         []float64{3},
		Colours:      []Colour{{"#d03020", 0.5}, {"#2050c0", 0.375}, {"#ffffff", 0.125}},
		SceneColours: [][]Colour{{{"#d03020", 1}}, {{"#2050c0", 0.75}, {"#ffffff", 0.25}}},
		video: concat("color=c=0xd03020:"+size+":d=3",
			"color=c=0x2050c0:"+size+":d=3,drawbox=x=0:y=0:w=160:h=90:color=white:t=fill"),
		audio: steady(6),
	}
	// FilmNoAudio: moving pattern cut to bars at 2 s, with no audio stream.
	FilmNoAudio = Film{
		Name: "no-audio", Duration: 4, FPS: 25, HasAudio: false,
		Cuts:  []float64{2},
		video: concat(src(moving, 2), src(bars, 2)),
	}
	// FilmLong: 20 s that never stop moving, cut every 5 s between the moving
	// pattern and its negative, for the frame budget (0.9 per second).
	FilmLong = Film{
		Name: "long", Duration: 20, FPS: 25, HasAudio: true,
		Cuts:  []float64{5, 10, 15},
		video: alternating(4, 5),
		audio: steady(20),
	}
	// FilmVeryLong: 140 s that never stop moving, cut every 20 s, for the
	// upper bound of the frame budget.
	FilmVeryLong = Film{
		Name: "very-long", Duration: 140, FPS: 25, HasAudio: true,
		Cuts:  []float64{20, 40, 60, 80, 100, 120},
		video: alternating(7, 20),
		audio: steady(140),
	}
	// FilmLongHold: 64 s, over a minute: the moving pattern, cut at 20 s to
	// still bars held for 22 s (unseen: a held picture gets no second
	// frame), cut at 42 s back to the moving pattern.
	FilmLongHold = Film{
		Name: "long-hold", Duration: 64, FPS: 25, HasAudio: true,
		Cuts:   []float64{20, 42},
		Static: []Span{{20, 42}},
		video:  concat(src(moving, 20), src(bars, 22), src(moving, 22)),
		audio:  steady(64),
	}
	// FilmCounter: 4 s at 24 fps (a frame is 1/24 s, so most frame times
	// have no exact 3-decimal form), still bars cut at frame 49 (2.041667 s)
	// to solid blue. A 48x48 block in the top-left corner shows the frame
	// number n in every frame: red (n%16)*16+8, green (n/16)*16+8 (read it
	// with CounterAt). Cuts holds the cut's exact time.
	FilmCounter = Film{
		Name: "counter", Duration: 4, FPS: 24, HasAudio: true,
		Cuts: []float64{49.0 / 24},
		video: "smptebars=s=320x180:r=24,trim=end_frame=49,setpts=PTS-STARTPTS[c0];" +
			"color=c=0x2050c0:s=320x180:r=24,trim=end_frame=47,setpts=PTS-STARTPTS[c1];" +
			"[c0][c1]concat=n=2:v=1:a=0,format=gbrp," +
			"geq=r='if(lt(X,48)*lt(Y,48),mod(N,16)*16+8,r(X,Y))':g='if(lt(X,48)*lt(Y,48),floor(N/16)*16+8,g(X,Y))'" +
			":b='if(lt(X,48)*lt(Y,48),128,b(X,Y))',format=yuv420p[v]",
		audio: steady(4),
	}
	// FilmLayer: the wall of cards slides left under a fixed band across the
	// top of the frame (bars and a title), which holds still: it holds to
	// 1.5 s, slides 1.5-3.5 s, then holds (as Timeless's cards sliding under
	// its fixed headline and dial). Only part of the frame moves, so it is
	// no camera move.
	FilmLayer = Film{
		Name: "layer", Duration: 5, FPS: 25, HasAudio: true,
		Layers: []Span{{1.5, 3.5}}, LayerHolds: "top",
		video: wall("l", 125) + ",zoompan=d=1:s=320x180:fps=25:z=2:x='120+260*" + ease(1.5, 3.5) + "':y=180[w];" +
			"smptebars=s=320x60:d=0.04,loop=loop=124:size=1,setpts=N/25/TB" +
			",drawtext=fontfile=" + fontFile + ":text='Fixed headline':fontsize=22:fontcolor=black:box=1:boxcolor=white:x=12:y=18[o];" +
			"[w][o]overlay=0:0:shortest=1,trim=duration=5[v]",
		audio: steady(5),
	}
	// FilmScale: a still phone (a frame of the test pattern) holds on the
	// left of a light ground. On the right a panel (bars) grows from 0.6x to
	// full size over 0.5-1.5 s while the rest holds, then swaps by scale:
	// it shrinks away to its centre over 2.5-2.8 s and the next panel (the
	// moving pattern, still) grows from its top-left corner over 2.8-3.2 s,
	// settled at 3.2 s (as Codex's window swaps at 18.4 and 23.1 s).
	FilmScale = Film{
		Name: "scale", Duration: 5, FPS: 25, HasAudio: true,
		Layers: []Span{{0.5, 1.5}}, LayerHolds: "left",
		Scales: []Span{{2.5, 3.2}},
		video: "color=c=0xdde2e6:" + size + ":d=5[g];" +
			"testsrc=s=90x150:d=0.04,loop=loop=124:size=1,setpts=N/25/TB[ph];" +
			"smptebars=s=140x110:d=0.04,loop=loop=124:size=1,setpts=N/25/TB" +
			",scale=w='max(2,140*(0.6+0.4*" + easeT(0.5, 1.5) + ")*(1-0.98*" + easeT(2.5, 2.8) + "))'" +
			":h='max(2,110*(0.6+0.4*" + easeT(0.5, 1.5) + ")*(1-0.98*" + easeT(2.5, 2.8) + "))':eval=frame[a];" +
			"testsrc2=s=140x110:d=0.04,loop=loop=124:size=1,setpts=N/25/TB" +
			",scale=w='max(2,140*(0.02+0.98*" + easeT(2.8, 3.2) + "))':h='max(2,110*(0.02+0.98*" + easeT(2.8, 3.2) + "))':eval=frame[b];" +
			"[g][ph]overlay=25:15:shortest=1[g1];" +
			"[g1][a]overlay=x='235-overlay_w/2':y='90-overlay_h/2':eval=frame:enable='lt(t,2.79)':shortest=1[g2];" +
			"[g2][b]overlay=x=165:y=35:eval=frame:enable='gte(t,2.79)':shortest=1,trim=duration=5[v]",
		audio: steady(5),
	}
	// FilmGraphics: a plain blue ground where white graphics (a box outline,
	// a bar and a title) fade in over 1.5-3.0 s, then hold: nothing moves.
	FilmGraphics = Film{
		Name: "graphics", Duration: 5, FPS: 25, HasAudio: true,
		Graphics: []Span{{1.5, 3}},
		video: src(solid, 3) + "[g];" + src(solid, 3.5) +
			",drawbox=x=40:y=30:w=240:h=120:color=white:t=4,drawbox=x=70:y=110:w=180:h=12:color=white:t=fill" +
			",drawtext=fontfile=" + fontFile + ":text='Graphics':fontsize=28:fontcolor=white:x=(w-tw)/2:y=55[o];" +
			"[g][o]xfade=transition=fade:duration=1.5:offset=1.5[v]",
		audio: steady(5),
	}
	// FilmObject: a small picture (a crop of the wall) in the middle of a
	// plain dark ground grows from 80 to 140 px wide over 1-4 s: no camera
	// move, since most of the frame has nothing to show one (as Stampede's
	// rocket on a black sky).
	FilmObject = Film{
		Name: "object", Duration: 5, FPS: 25, HasAudio: true,
		video: "color=c=0x1a1d24:" + size + ":d=5[g];" +
			wall("o", 125) + ",crop=640:360:80:40" +
			",scale=w='2*trunc(40+30*clip((t-1)/3,0,1))':h=-2:eval=frame[o];" +
			"[g][o]overlay=x='(W-w)/2':y='(H-h)/2':eval=frame:shortest=1,trim=duration=5[v]",
		audio: steady(5),
	}
	// FilmTitleCards: three title cards, dark text typing on a plain light
	// ground, each cut to and held 2 s, with the moving pattern between them:
	// cards at 0, 4 and 8 s (as Codex's chapter cards).
	FilmTitleCards = Film{
		Name: "title-cards", Duration: 11, FPS: 25, HasAudio: true,
		Cuts:       []float64{2, 4, 6, 8, 10},
		TitleCards: []float64{0, 4, 8},
		video: concat(lightCard(2)+typedAt("Use it anywhere", 0.2, 0.06, 70, 80, 22, "black"),
			src(moving, 2),
			lightCard(2)+typedAt("Control it all", 0.2, 0.06, 80, 80, 22, "black"),
			src(moving, 2)+",negate",
			lightCard(2)+typedAt("Ship today", 0.2, 0.06, 100, 80, 22, "black"),
			src(moving, 1)),
		audio: steady(11),
	}
	// FilmSquare: 4 s of the moving pattern in a 240x240 frame, for stills of
	// a square film.
	FilmSquare = Film{
		Name: "square", Duration: 4, FPS: 25, HasAudio: true,
		video: "testsrc2=s=240x240:r=25:d=4[v]",
		audio: steady(4),
	}
)

// beats are the times from, from+step, ... up to to.
func beats(from, to, step float64) []float64 {
	var out []float64
	for i := 0; from+float64(i)*step <= to+1e-9; i++ {
		out = append(out, from+float64(i)*step)
	}
	return out
}

// typed draws text typing on, one letter every step seconds from start, at a
// fixed place so the letters already in never move. Each prefix shows until
// the next one (enable times sit 0.01 s early, off the frame times).
func typed(text string, start, step float64) string {
	return typedAt(text, start, step, 40, 80, 20, "white")
}

// typedAt is typed at (x, y), in a size and colour of its own.
func typedAt(text string, start, step float64, x, y, size int, colour string) string {
	var b strings.Builder
	for k := range len(text) {
		from := start + float64(k)*step - 0.01
		enable := fmt.Sprintf("gte(t,%g)", from)
		if k+1 < len(text) {
			enable = fmt.Sprintf("between(t,%g,%g)", from, from+step-0.001)
		}
		fmt.Fprintf(&b, ",drawtext=fontfile=%s:text='%s':fontsize=%d:fontcolor=%s:x=%d:y=%d:enable='%s'",
			fontFile, text[:k+1], size, colour, x, y, enable)
	}
	return b.String()
}

// squares draws n small white squares in a row, the k-th appearing at
// start+k*step and staying.
func squares(n int, start, step float64) string {
	var b strings.Builder
	for k := range n {
		fmt.Fprintf(&b, ",drawbox=x=%d:y=84:w=12:h=12:color=white:t=fill:enable='gte(t,%g)'", 60+40*k, start+float64(k)*step-0.01)
	}
	return b.String()
}

// wall is a filtergraph (labels prefixed with p) for one still 1280x720
// frame, held for n frames: cards of different pictures laid out on a plain
// light ground, like a wall of artwork a launch film drifts over.
func wall(p string, n int) string {
	return strings.NewReplacer("$", p).Replace("color=c=0xdde2e6:s=1280x720:d=0.04[$w0];"+
		"testsrc2=s=360x200:d=0.04[$c1];smptebars=s=300x220:d=0.04[$c2];"+
		"mandelbrot=s=320x320:end_pts=1[$c3];rgbtestsrc=s=280x200:d=0.04,hflip[$c4];"+
		"testsrc=s=260x260:d=0.04[$c5];"+
		"[$w0][$c1]overlay=80:70:shortest=1[$w1];[$w1][$c2]overlay=560:40:shortest=1[$w2];"+
		"[$w2][$c3]overlay=920:330:shortest=1[$w3];[$w3][$c4]overlay=260:420:shortest=1[$w4];"+
		"[$w4][$c5]overlay=620:380:shortest=1") +
		fmt.Sprintf(",loop=loop=%d:size=1,setpts=N/25/TB", n-1)
}

// ease is a zoompan expression going smoothly from 0 at from seconds to 1 at
// to (smoothstep on the input time).
func ease(from, to float64) string {
	u := fmt.Sprintf("clip((in/25-%g)/%g,0,1)", from, to-from)
	return fmt.Sprintf("(%s*%s*(3-2*%s))", u, u, u)
}

// alternating is n moving shots of d seconds each, cut between the moving
// pattern and its negative.
func alternating(n int, d float64) string {
	srcs := make([]string, n)
	for i := range srcs {
		srcs[i] = src(moving, d)
		if i%2 == 1 {
			srcs[i] += ",negate"
		}
	}
	return concat(srcs...)
}

// Films lists every fixture film.
func Films() []Film {
	return []Film{FilmEdgeCut, FilmTypingDissolve, FilmLongBuild, FilmGlowType, FilmTypeLines, FilmCuts, FilmFade, FilmWhip, FilmSlide, FilmRadial, FilmPush, FilmPull, FilmCutInMove, FilmWhipIntoMove, FilmWhipChain, FilmPan, FilmDip, FilmToBlack, FilmOverlay, FilmFlash, FilmStatic, FilmSound, FilmBeat, FilmSilentTrack, FilmTitleCard, FilmEndCard, FilmBlip, FilmLastState, FilmTyping, FilmDriftTyping, FilmTurn, FilmPulse, FilmBuild, FilmColours, FilmNoAudio, FilmLong, FilmVeryLong, FilmLongHold, FilmSquare, FilmCounter, FilmLayer, FilmScale, FilmGraphics, FilmObject, FilmTitleCards, FilmTypeOnPicture, FilmTitleGrow, FilmSettle, FilmPullTop, FilmOverlayTilt, FilmLayerGrow, FilmPanDissolve, FilmLogoIn, FilmTypingDip, FilmLogoSpin, FilmSlideOn, FilmPushSubject, FilmLogoEase, FilmLayerRise, FilmLayerUp, FilmScaleBoth, FilmFadeCaption, FilmHeadlineOff, FilmPanelJump, FilmMenuDim, FilmCloseLines, FilmGradientCard}
}

// CounterAt reads the frame number FilmCounter's corner block shows in a
// still of it (any width), or -1 when the block shows no number.
func CounterAt(img image.Image) int {
	b := img.Bounds()
	scale := float64(b.Dx()) / 320
	var r, g, n float64
	for y := int(14 * scale); y < int(34*scale); y++ {
		for x := int(14 * scale); x < int(34*scale); x++ {
			cr, cg, _, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
			r += float64(cr >> 8)
			g += float64(cg >> 8)
			n++
		}
	}
	r, g = r/n, g/n
	lo, hi := math.Round((r-8)/16), math.Round((g-8)/16)
	if math.Abs(r-(lo*16+8)) > 6 || math.Abs(g-(hi*16+8)) > 6 {
		return -1
	}
	return int(lo + 16*hi)
}

// fontFile is copied into the fixture folder, where ffmpeg runs, so drawtext
// needs no path escaping and no fontconfig.
const fontFile = "font.ttf"

var (
	fixMu   sync.Mutex
	fixOnce = map[string]*sync.Once{}
	fixErr  = map[string]error{}
)

// Path generates the film once per test run (cached across tests) and
// returns its path. Treat the file as read-only; copy it to change it.
func (f Film) Path(t testing.TB) string {
	t.Helper()
	if runDir == "" {
		t.Fatal("testkit: call testkit.Main from TestMain")
	}
	dir := filepath.Join(runDir, "fixtures")
	dst := filepath.Join(dir, f.Name+".mp4")
	fixMu.Lock()
	once, ok := fixOnce[f.Name]
	if !ok {
		once = new(sync.Once)
		fixOnce[f.Name] = once
	}
	fixMu.Unlock()
	once.Do(func() {
		err := f.generate(dir, dst)
		fixMu.Lock()
		fixErr[f.Name] = err
		fixMu.Unlock()
	})
	fixMu.Lock()
	err := fixErr[f.Name]
	fixMu.Unlock()
	if err != nil {
		t.Fatalf("testkit: generating fixture %s: %v", f.Name, err)
	}
	return dst
}

func (f Film) generate(dir, dst string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if strings.Contains(f.video, fontFile) {
		if err := ensureFont(dir); err != nil {
			return err
		}
	}
	graph := f.video
	if f.audio != "" {
		graph += ";" + f.audio
	}
	args := []string{"-v", "error", "-y", "-filter_complex", graph, "-map", "[v]"}
	if f.audio != "" {
		args = append(args, "-map", "[a]", "-c:a", "aac", "-b:a", "128k")
	}
	args = append(args, "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-r", fmt.Sprint(f.FPS),
		"-t", fmt.Sprint(f.Duration), filepath.Base(dst))
	cmd := exec.Command("ffmpeg", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, out)
	}
	return nil
}

var fontOnce sync.Once
var fontErr error

func ensureFont(dir string) error {
	fontOnce.Do(func() {
		src := filepath.Join(os.Getenv("WINDIR"), "Fonts", "arial.ttf")
		b, err := os.ReadFile(src)
		if err != nil {
			fontErr = fmt.Errorf("drawtext needs a font: %w", err)
			return
		}
		fontErr = os.WriteFile(filepath.Join(dir, fontFile), b, 0o644)
	})
	return fontErr
}

// easeT is ease as a filter expression on the time t (for scale and
// overlay, which have no input frame count).
func easeT(from, to float64) string {
	u := fmt.Sprintf("clip((t-%g)/%g,0,1)", from, to-from)
	return fmt.Sprintf("(%s*%s*(3-2*%s))", u, u, u)
}

// lightCard is a plain light ground held d seconds, for title cards.
func lightCard(d float64) string { return fmt.Sprintf("color=c=0xf6f5f2:"+size+":d=%g", d) }
