package testkit

import (
	"fmt"
	"strings"
)

// Fixture films for the closer looks the task file lists: changing text cut
// off by a transition, and stretches of one scene that overlap or touch.
var (
	// FilmTypingDissolve: a still dark card where the line "Everyone
	// deserves beautiful type, everywhere" types on, a letter every 0.1 s
	// from 0.3 s, and is cut off unfinished by a cross-fade into the moving
	// pattern over 3.0-3.6 s (as Timeless's typed line, cut off by a
	// dissolve at 4.3 s). Reveals holds the typing up to the fade.
	FilmTypingDissolve = Film{
		Name: "typing-dissolve", Duration: 6, FPS: 25, HasAudio: true,
		Fades:   []Span{{3, 3.6}},
		Reveals: []Span{{0.3, 3}},
		video: src(card, 3.6) + typedAt("Everyone deserves beautiful type, everywhere", 0.3, 0.1, 20, 80, 14, "white") +
			"[x];" + src(moving, 3) + "[y];[x][y]xfade=transition=fade:duration=0.6:offset=3[v]",
		audio: steady(6),
	}
	// FilmLongBuild: 64 s, over a minute: the moving pattern, cut at 20 s to
	// a still dark card where small squares arrive one at a time, every
	// 1.5 s from 24 s to 37.5 s, held to a cut at 42 s back to the moving
	// pattern. Things keep arriving in the card scene slower than its frames
	// are sampled, so its changing and unseen stretches overlap or touch.
	FilmLongBuild = Film{
		Name: "long-build", Duration: 64, FPS: 25, HasAudio: true,
		Cuts:   []float64{20, 42},
		Builds: []Span{{24, 37.5}},
		video:  concat(src(moving, 20), src(card, 22)+bursts(4, 3, 4, 4, 0.2), src(moving, 22)),
		audio:  steady(64),
	}
)

// bursts draws n bursts of k small white squares on a row each, the bursts
// every gap seconds from start (of its own source), the squares of a burst
// step seconds apart; every square stays.
func bursts(n, k int, start, gap, step float64) string {
	var b strings.Builder
	for i := range n {
		for j := range k {
			fmt.Fprintf(&b, ",drawbox=x=%d:y=%d:w=14:h=14:color=white:t=fill:enable='gte(t,%g)'",
				30+40*j, 20+40*i, start+float64(i)*gap+float64(j)*step-0.01)
		}
	}
	return b.String()
}

// FilmTypeLines: a still dark 640x360 card with two lines of white type
// in one face and size (48 px Arial): "TYPE" (capitals) from y 60 px and
// "Typography" (mixed case, with descenders) from y 160 px, both from x 40
// px. A crop around both holds two lines; the second line's cap height
// (ascender to baseline) matches the first's, its descenders below.
var FilmTypeLines = Film{
	Name: "type-lines", Duration: 4, FPS: 25, HasAudio: true,
	video: "color=c=0x101418:s=640x360:r=25:d=4" +
		",drawtext=fontfile=" + fontFile + ":text='TYPE':fontsize=48:fontcolor=white:x=40:y=60" +
		",drawtext=fontfile=" + fontFile + ":text='Typography':fontsize=48:fontcolor=white:x=40:y=160[v]",
	audio: steady(4),
}

// FilmCloseLines: a still dark 640x360 card with white Arial type: a small
// "CHAPTER 1" (16 px, cap height 11.5 px, 3.2 %) from y 60 px, 13 px over
// "STAMPEDE" (64 px, cap height 46 px, 12.7 %) from y 86 px (as Stampede's
// 'CHAPTER1' over 'STAMPEDE'); and from y 230 px three lines of 28 px
// capitals (cap height 20 px, 5.6 %) set 23 px apart, "TO 20", "NUCLEAR"
// and "PLANTS", the gaps between them a few px and not all empty (as
// Stampede's '≈ TO 20 / NUCLEAR / PLANTS' label). Each block is that many
// lines, each line its own cap height.
var FilmCloseLines = Film{
	Name: "close-lines", Duration: 4, FPS: 25, HasAudio: true,
	video: "color=c=0x101418:s=640x360:r=25:d=4" +
		",drawtext=fontfile=" + fontFile + ":text='CHAPTER 1':fontsize=16:fontcolor=white:x=40:y=60" +
		",drawtext=fontfile=" + fontFile + ":text='STAMPEDE':fontsize=64:fontcolor=white:x=40:y=86" +
		",drawtext=fontfile=" + fontFile + ":text='TO 20':fontsize=28:fontcolor=white:x=40:y=230" +
		",drawtext=fontfile=" + fontFile + ":text='NUCLEAR':fontsize=28:fontcolor=white:x=40:y=253" +
		",drawtext=fontfile=" + fontFile + ":text='PLANTS':fontsize=28:fontcolor=white:x=40:y=276[v]",
	audio: steady(4),
}

// FilmGradientCard: a still card whose grey ground runs from dark (luma
// 48) at the left edge to light (176) at the right, with a white bar 200
// px wide and 30 px tall at (60, 75). A crop through the bar runs into its
// sides on a ground that isn't flat.
var FilmGradientCard = Film{
	Name: "gradient-card", Duration: 3, FPS: 25, HasAudio: true,
	video: "color=c=black:" + size + ":d=3,format=gray,geq=lum='48+128*X/W',format=yuv420p" +
		",drawbox=x=60:y=75:w=200:h=30:color=white:t=fill[v]",
	audio: steady(3),
}

// FilmGlowType: a still dark card with a bar of glowing white type: a word
// whose capitals touch, drawn as one white bar 240 px wide and 40 px tall
// (22.22 % of the height) at (40, 70), with a soft glow around it (as
// Stampede's glowing STAMPEDE, or Timeless's serif T touching its i). A
// crop through it at the sides runs into its left and right edges.
var FilmGlowType = Film{
	Name: "glow-type", Duration: 4, FPS: 25, HasAudio: true,
	video: src(card, 4) + ",drawbox=x=40:y=70:w=240:h=40:color=white:t=fill,split[a][b];" +
		"[b]gblur=sigma=3[g];[a][g]blend=all_mode=lighten[v]",
	audio: steady(4),
}

// FilmPillText: a still grey (0x808080) 640x360 card with a white rounded
// box (a pill, its corners stepped) 440 px wide and 50 px tall (13.9 % of
// the height) from (100, 150), and inside it dark (0x202020) 20 px Arial
// type "Everyone deserv" from (124, 165): cap height about 14 px, 4.0 %, and
// at its right end a dark send button 34 px square (9.4 %) from (494, 158)
// with a white arrow bar in it (as Timeless's typed field in its white
// pill). A crop around the pill holds one line of text inside a filled
// shape; a crop inside the pill, text and button side by side on white.
var FilmPillText = Film{
	Name: "pill-text", Duration: 3, FPS: 25, HasAudio: true,
	video: "color=c=0x808080:s=640x360:r=25:d=3" +
		",drawbox=x=108:y=150:w=424:h=50:color=white:t=fill" +
		",drawbox=x=100:y=158:w=440:h=34:color=white:t=fill" +
		",drawbox=x=103:y=153:w=434:h=44:color=white:t=fill" +
		",drawtext=fontfile=" + fontFile + ":text='Everyone deserv':fontsize=20:fontcolor=0x202020:x=124:y=165" +
		",drawbox=x=494:y=158:w=34:h=34:color=0x202020:t=fill" +
		",drawbox=x=509:y=164:w=4:h=22:color=white:t=fill[v]",
	audio: steady(3),
}

// FilmEdgeCut: 4 s at 24 fps, still bars cut at frame 56 (2.333333 s,
// written 2.333: a scene start whose 3-decimal time falls a hair before
// it, as Stampede's 25.333) to solid blue.
var FilmEdgeCut = Film{
	Name: "edge-cut", Duration: 4, FPS: 24, HasAudio: true,
	Cuts: []float64{56.0 / 24},
	video: "smptebars=s=320x180:r=24,trim=end_frame=56,setpts=PTS-STARTPTS[c0];" +
		"color=c=0x2050c0:s=320x180:r=24,trim=end_frame=40,setpts=PTS-STARTPTS[c1];" +
		"[c0][c1]concat=n=2:v=1:a=0[v]",
	audio: steady(4),
}
