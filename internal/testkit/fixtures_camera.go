package testkit

// Fixture films for the camera table: things changing on a still frame that
// no camera move explains, and part of the frame settling under a still
// band.
var (
	// FilmTypeOnPicture: a still dark card with a small picture on its left
	// (a frame of the test pattern), where the line "Ship it today" types
	// on to its right, a letter every 0.1 s from 1.0 s, fully in at 2.2 s
	// and held to the end (as Codex's recap lines typing on beside a still
	// logo at 57-60 s). Text appearing is no move of any kind.
	FilmTypeOnPicture = Film{
		Name: "type-on-picture", Duration: 4, FPS: 25, HasAudio: true,
		Reveals: []Span{{1.0, 2.2}},
		video: src(card, 4) + "[g];testsrc=s=90x90:d=0.04,loop=loop=99:size=1,setpts=N/25/TB[p];" +
			"[g][p]overlay=20:45:shortest=1" + typedAt("Ship it today", 1.0, 0.1, 130, 75, 24, "white") + ",trim=duration=4[v]",
		audio: steady(4),
	}
	// FilmTitleGrow: a plain light ground where a small dark title in the
	// top-left corner fades in while it grows from 0.6x to full size (70 px
	// wide) and moves up and to the left over 0-0.8 s, then holds to the end
	// (as Timeless's opening title, 0-0.75 s). The title changing is no hold
	// and no camera move.
	FilmTitleGrow = Film{
		Name: "title-grow", Duration: 3, FPS: 25, HasAudio: true,
		Graphics: []Span{{0, 0.8}},
		video: "color=c=0xdde2e6:" + size + ":d=3[g];" +
			"color=c=0xdde2e6:s=200x56:d=0.04,format=rgba,colorkey=0xdde2e6:0.01" +
			",drawtext=fontfile=" + fontFile + ":text='Timeless':fontsize=44:fontcolor=0x202020:x=4:y=4" +
			",loop=loop=74:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(35*(0.6+0.4*" + easeT(0, 0.8) + "))':h=-2:eval=frame,fade=t=in:st=0:d=0.8:alpha=1[t];" +
			"[g][t]overlay=x='24-14*" + easeT(0, 0.8) + "':y='24-14*" + easeT(0, 0.8) + "':eval=frame:shortest=1,trim=duration=3[v]",
		audio: steady(3),
	}
	// FilmPullTop: the camera pulls back from the wall of cards towards its
	// top edge (3.6x to 1.2x over 3.0-3.5 s, the top of the frame held where
	// it is, so the picture also slides down as it shrinks) and over its
	// last 0.3 s gives way to still negated bars, settled at 3.5 s (as
	// Codex's pull-backs at 15.3 and 40.7 s, which move the picture as much
	// as they scale it). The camera table calls it the pull-out the scene
	// table measures.
	FilmPullTop = Film{
		Name: "pull-top", Duration: 6, FPS: 25, HasAudio: true,
		Pulls: []Span{{3, 3.5}},
		video: wall("p", 100) + ",zoompan=d=1:s=320x180:fps=25:z='3.6-2.4*" + ease(3, 3.5) + "'" +
			":x='iw/2-iw/zoom/2':y=0,trim=duration=3.5[x];" + src(bars, 2.8) + ",negate[y];" +
			"[x][y]xfade=transition=fade:duration=0.3:offset=3.2[v]",
		audio: steady(6),
	}
	// FilmSettle: as FilmLayer, a band across the top of the frame (bars
	// and a title) holds still while the wall of cards under it rises 20 px
	// and settles, slowing to a stop, over 1.0-2.0 s, then holds (as
	// Timeless's cards settling under its fixed title and dial at 2.5-3.0
	// s). Only part of the frame moves: no pan or tilt anywhere.
	FilmSettle = Film{
		Name: "settle", Duration: 3, FPS: 25, HasAudio: true,
		Layers: []Span{{1.0, 2.0}}, LayerHolds: "top",
		video: wall("s", 75) + ",zoompan=d=1:s=320x180:fps=25:z=2:x=200:y='200+40*(1-pow(1-clip((in/25-1),0,1),3))'[w];" +
			"smptebars=s=320x60:d=0.04,loop=loop=74:size=1,setpts=N/25/TB" +
			",drawtext=fontfile=" + fontFile + ":text='Fixed headline':fontsize=22:fontcolor=black:box=1:boxcolor=white:x=12:y=18[o];" +
			"[w][o]overlay=0:0:shortest=1,trim=duration=3[v]",
		audio: steady(3),
	}
)
