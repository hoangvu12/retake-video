package testkit

// Fixtures for telling a layer from a camera move, fades and typing from
// holds, and where an end card starts.
var (
	// FilmOverlayTilt: the camera tilts down over the wall of cards (the
	// picture rises 60 px of the 720 px wall, 1.5-3.0 s) while a small
	// caption in the bottom-left corner drifts 5 px right, then holds (as
	// Stampede's caption over the start of its tilt-down at 3.3-4.5 s).
	// Nothing holds within half a percent of the frame: a tilt, no layer.
	FilmOverlayTilt = Film{
		Name: "overlay-tilt", Duration: 4, FPS: 25, HasAudio: true,
		Moves: []Span{{1.5, 3}},
		video: wall("t", 100) + ",zoompan=d=1:s=320x180:fps=25:z=2:x=200:y='120+60*" + ease(1.5, 3) + "'" +
			",drawtext=fontfile=" + fontFile + ":text='COWBOY SPACE':fontsize=12:fontcolor=white:box=1:boxcolor=0x202020" +
			":x='16+5*" + easeT(1.5, 3) + "':y=150,trim=duration=4[v]",
		audio: steady(4),
	}
	// FilmLayerGrow: a still band of bars on the right of a light ground
	// holds while a phone on the left (a frame of the test pattern) grows
	// from 60 to 110 px wide about its centre over 1.0-1.9 s, then holds
	// (as Codex's phone growing 1.85x at 3.8-4.7 s). The phone scaling is a
	// push-in on it, with its factor, not a layer moving one way.
	FilmLayerGrow = Film{
		Name: "layer-grow", Duration: 3.5, FPS: 25, HasAudio: true,
		video: "color=c=0xdde2e6:" + size + ":d=3.5[g];" +
			"smptebars=s=60x150:d=0.04,loop=loop=87:size=1,setpts=N/25/TB[b];" +
			"testsrc=s=110x138:d=0.04,loop=loop=87:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(30*(1+0.8333*" + easeT(1, 1.9) + "))':h=-2:eval=frame[p];" +
			"[g][b]overlay=250:15:shortest=1[g1];" +
			"[g1][p]overlay=x='110-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1,trim=duration=3.5[v]",
		audio: steady(3.5),
	}
	// FilmPanDissolve: the camera pans right over the wall of cards from
	// 0.5 s and keeps panning as the picture dissolves through its plain
	// ground (fading out over 2.6-3.0 s, held to 3.2 s, bars fading in to
	// 3.6 s). No camera move is read through the dissolve.
	FilmPanDissolve = Film{
		Name: "pan-dissolve", Duration: 5, FPS: 25, HasAudio: true,
		Fades: []Span{{2.6, 3.6}},
		video: wall("a", 75) + ",zoompan=d=1:s=320x180:fps=25:z=2:x='100+60*clip(in/25-0.5,0,9)':y=120,trim=duration=3[a];" +
			"color=c=0xdde2e6:" + size + ":d=1[g];" + src(bars, 1.8) + "[b];" +
			"[a][g]xfade=transition=fade:duration=0.4:offset=2.6[ag];" +
			"[ag][b]xfade=transition=fade:duration=0.4:offset=3.2[v]",
		audio: steady(5),
	}
	// FilmLogoIn: the moving pattern, cut at 3 s to a dark card where a
	// grey ring logo grows 1.6x over 3.0-4.0 s, slowing as it lands, then
	// holds to the end at 6 s (as Codex's logo growing 1.8x by 0.4-1.1 a
	// frame before it holds at 62.9 s). The end card holds from 4.0 s.
	FilmLogoIn = Film{
		Name: "logo-in", Duration: 6, FPS: 25, HasAudio: true,
		Cuts: []float64{3},
		video: src(moving, 3) + "[m];" + src(card, 3) + "[c];" +
			"color=c=0x101418:s=100x100:d=0.04,format=gray" +
			",geq=lum='if(lt(abs(hypot(X-50,Y-50)-36),6),140,if(lt(hypot(X-50,Y-50),14),140,16))',format=yuv420p" +
			",loop=loop=74:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(31.25*(1+0.6*(1-pow(1-clip(t,0,1),2))))':h=-2:eval=frame[l];" +
			"[c][l]overlay=x='160-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1[e];" +
			"[m][e]concat=n=2:v=1:a=0[v]",
		audio: steady(6),
	}
	// FilmTypingDip: a light card where a grey line types on, a letter
	// every 0.1 s from 0.3 s, and keeps typing as the card fades out to its
	// plain ground over 3.0-3.5 s (its last frames a washed-out veil), the
	// ground held to 3.6 s and bars fading in to 4.0 s (as Timeless's typed
	// line typing into its dissolve at 4.35 s). The plainest frame is on
	// the ground, 3.5-3.6 s.
	FilmTypingDip = Film{
		Name: "typing-dip", Duration: 6, FPS: 25, HasAudio: true,
		Fades:   []Span{{3, 4}},
		Reveals: []Span{{0.3, 3.5}},
		video: lightCard(3.5) + typedAt("Everyone deserves beautiful type, everywhere you go", 0.3, 0.1, 12, 80, 13, "0x808080") + "[a];" +
			"color=c=0xdde2e6:" + size + ":d=1[g];" + src(bars, 2.4) + "[b];" +
			"[a][g]xfade=transition=fade:duration=0.5:offset=3[ag];" +
			"[ag][b]xfade=transition=fade:duration=0.4:offset=3.6[v]",
		audio: steady(6),
	}
)
