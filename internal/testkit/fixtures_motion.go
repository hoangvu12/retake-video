package testkit

import (
	"fmt"
	"strings"
)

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
	// FilmLayerRise: a still band of bars on the right of a light ground
	// holds while a phone (a frame of the test pattern, 150 px wide) rises
	// 18 px (10 % of the frame's height) at the same width over 1.0-1.8 s,
	// and a dark sheet at the bottom left slides down 40 px, partly out of
	// the frame (as Codex's phone rising about 10 % at 64.2 % wide while a
	// sheet slides down, 43.1-43.9 s). The parts move two ways, but nothing
	// grows: the layer moves up.
	FilmLayerRise = Film{
		Name: "layer-rise", Duration: 3.5, FPS: 25, HasAudio: true,
		video: "color=c=0xdde2e6:" + size + ":d=3.5[g];" +
			"smptebars=s=60x150:d=0.04,loop=loop=87:size=1,setpts=N/25/TB[b];" +
			"testsrc=s=150x220:d=0.04,loop=loop=87:size=1,setpts=N/25/TB[p];" +
			"color=c=0x303840:s=70x40:d=0.04,drawbox=x=8:y=10:w=40:h=6:color=white:t=fill" +
			",drawbox=x=8:y=24:w=54:h=6:color=0xa0a0a0:t=fill,loop=loop=87:size=1,setpts=N/25/TB[s];" +
			"[g][b]overlay=250:15:shortest=1[g1];" +
			"[g1][p]overlay=x=80:y='30-18*" + easeT(1, 1.8) + "':eval=frame:shortest=1[g2];" +
			"[g2][s]overlay=x=5:y='125+40*" + easeT(1, 1.8) + "':eval=frame:shortest=1,trim=duration=3.5[v]",
		audio: steady(3.5),
	}
	// FilmFadeCaption: a dark card where the caption "COWBOY SPACE" fades in
	// over 1.5-1.9 s, readable well before it is full (as Stampede's caption
	// at 2.75 s, settled only at 2.875 s), held to the end. Its arrival
	// starts at the first frame showing it, not where it settles.
	FilmFadeCaption = Film{
		Name: "fade-caption", Duration: 4, FPS: 25, HasAudio: true,
		video: fmt.Sprintf(card, 4.0) + ",drawtext=fontfile=" + fontFile +
			":text='COWBOY SPACE':fontsize=22:fontcolor=white:x=40:y=110:alpha='clip((t-1.5)/0.4,0,1)'[v]",
		audio: steady(4),
	}
	// FilmHeadlineOff: a dark card holds a large three-line headline, which
	// fades out over 1.7-2.2 s as a small white mark lands at the right at
	// 2.0 s (as Stampede's
	// headline typing off at 11.2 s while the globe's outline sharpens). Far
	// more ink goes than comes: its row in the Arrivals table reads as
	// leaving.
	FilmHeadlineOff = Film{
		Name: "headline-off", Duration: 4, FPS: 25, HasAudio: true,
		video: fmt.Sprintf(card, 4.0) +
			",drawtext=fontfile=" + fontFile + ":text='20,000':fontsize=34:fontcolor=white:x=20:y=30:alpha='clip((2.2-t)/0.5,0,1)'" +
			",drawtext=fontfile=" + fontFile + ":text='SATELLITES':fontsize=34:fontcolor=white:x=20:y=70:alpha='clip((2.2-t)/0.5,0,1)'" +
			",drawtext=fontfile=" + fontFile + ":text='IN ORBIT':fontsize=34:fontcolor=white:x=20:y=110:alpha='clip((2.2-t)/0.5,0,1)'" +
			",drawbox=x=270:y=84:w=5:h=5:color=white:t=fill:enable='gte(t,2)'[v]",
		audio: steady(4),
	}
	// FilmScaleBoth: on a light ground a phone (a frame of the test pattern)
	// stands on the left and a panel (bars) on the right. Over 2.5-2.9 s the
	// panel grows from 0.3x to full size while the phone shrinks to 0.8x
	// about its centre (as Codex's panel growing as its phone shrinks
	// 0.81x, 16.067-16.433 s): two parts scale, nothing on that side holds.
	FilmScaleBoth = Film{
		Name: "scale-both", Duration: 5, FPS: 25, HasAudio: true,
		// The eased scale's last frames move less than a step: the new
		// picture settles by 2.84 s.
		Scales: []Span{{2.5, 2.84}},
		video: "color=c=0xdde2e6:" + size + ":d=5[g];" +
			"testsrc=s=90x150:d=0.04,loop=loop=124:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(45*(1-0.2*" + easeT(2.5, 2.9) + "))':h='2*trunc(75*(1-0.2*" + easeT(2.5, 2.9) + "))':eval=frame[ph];" +
			"smptebars=s=140x110:d=0.04,loop=loop=124:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(70*(0.3+0.7*" + easeT(2.5, 2.9) + "))':h='2*trunc(55*(0.3+0.7*" + easeT(2.5, 2.9) + "))':eval=frame[a];" +
			"[g][ph]overlay=x='70-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1[g1];" +
			"[g1][a]overlay=x='235-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1,trim=duration=5[v]",
		audio: steady(5),
	}
	// FilmLayerUp: the wall of cards slides up 60 px (a third of the
	// frame's height, under a fifth of its width) over 1.5-3.0 s beside a
	// fixed band of bars down the left of the frame, which holds still. A
	// layer moving up gives its amount in % of the height.
	FilmLayerUp = Film{
		Name: "layer-up", Duration: 4.5, FPS: 25, HasAudio: true,
		video: wall("u", 113) + ",zoompan=d=1:s=320x180:fps=25:z=2:x=300:y='100+120*" + ease(1.5, 3.0) + "'[w];" +
			"smptebars=s=80x180:d=0.04,loop=loop=112:size=1,setpts=N/25/TB[o];" +
			"[w][o]overlay=0:0:shortest=1,trim=duration=4.5[v]",
		audio: steady(4.5),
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
	// FilmLogoSpin: the moving pattern, cut at 2 s to a plain white card
	// where a grey mark (a ring around three spokes) grows from 16 to 28 px
	// high (8.9 to 15.6 % of the frame, 1.75x) while it turns 30 degrees,
	// over 2.0-2.6 s, slowing as it lands, then holds to the end at 5 s (as
	// Codex's logo growing 1.8x, turning as it grows, before it holds at
	// 62.8 s). The scale-in is the mark's own growth.
	FilmLogoSpin = Film{
		Name: "logo-spin", Duration: 5, FPS: 25, HasAudio: true,
		Cuts: []float64{2},
		video: src(moving, 2) + "[m];" + src(white, 3) + "[c];" +
			"color=c=white:s=100x100:r=25:d=3,format=gray" +
			",geq=lum='if(lt(abs(hypot(X-50,Y-50)-41),7),70,if(lt(hypot(X-50,Y-50),34)*lt(abs(sin(3*(atan2(Y-50,X-50)-0.5236*(1-pow(1-clip(T/0.6,0,1),2))))),0.3),70,255))'" +
			",format=yuv420p,scale=w='2*trunc(8*(1+0.75*(1-pow(1-clip(t/0.6,0,1),2))))':h=-2:eval=frame[l];" +
			"[c][l]overlay=x='160-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1[e];" +
			"[m][e]concat=n=2:v=1:a=0[v]",
		audio: steady(5),
	}
	// FilmLogoEase: the moving pattern, cut at 2 s to a plain white card
	// where a grey ring mark grows from 15 to 30 px high (8.4 to 16.7 % of
	// the frame, 2x): fast to 26 px by 2.4 s, then easing on, slower and
	// slower, the last 4 px by 3.6 s, and holds to the end at 6 s (as
	// Codex's logo growing to 14.4 % wide by 62.83 s, then 15.0 % at 62.93
	// and 15.6 % by about 63.3 s). Drawn at four times the size and scaled
	// down, so the slow tail grows by fractions of a pixel. The end card
	// holds once the mark is within half a percent of its final size, about
	// 3.4 s.
	FilmLogoEase = Film{
		Name: "logo-ease", Duration: 6, FPS: 25, HasAudio: true,
		Cuts: []float64{2},
		video: src(moving, 2) + "[m];" + "color=c=white:s=1280x720:r=25:d=4[c];" +
			"color=c=white:s=400x400:d=0.04,format=gray" +
			",geq=lum='if(lt(abs(hypot(X-200,Y-200)-160),28),90,if(lt(hypot(X-200,Y-200),56),90,255))',format=yuv420p" +
			",loop=loop=99:size=1,setpts=N/25/TB" +
			",scale=w='2*trunc(2*(16+12*(1-pow(1-clip(t/0.4,0,1),2))+4*(1-pow(1-clip((t-0.4)/1.2,0,1),2))))':h=-2:eval=frame[l];" +
			"[c][l]overlay=x='640-overlay_w/2':y='360-overlay_h/2':eval=frame:shortest=1,scale=320:180[e];" +
			"[m][e]concat=n=2:v=1:a=0[v]",
		audio: steady(6),
	}
	// FilmSlideOn: still bars slide up out of the frame over a white card
	// with a dark bar near its foot (a phone's text field), which rises
	// behind them, fills the frame at 3.3 s and keeps rising, slowing, 40 px
	// more by 3.9 s (as Codex's phone sliding up at 6.07-6.50 s and rising
	// 12 % more by 6.9 s). The new picture has settled at 3.36 s, where the
	// fast rise has given way to the slow one: the slide's move runs on past
	// the scene table's span.
	FilmSlideOn = Film{
		Name: "slide-on", Duration: 6, FPS: 25, HasAudio: true,
		Slides: []Span{{3, 3.36}},
		video: src(bars, 6) + "[b];" +
			"color=c=0x7050c0:s=320x240:r=25:d=6,drawbox=x=40:y=0:w=240:h=232:color=0xf4f4f4:t=fill" +
			",drawbox=x=60:y=170:w=200:h=40:color=0x303030:t=fill" +
			",drawtext=fontfile=" + fontFile + ":text='Dani needs':fontsize=16:fontcolor=white:x=72:y=180[p];" +
			"[b][p]vstack=inputs=2,crop=320:180:0:'180*clip((t-3)/0.3,0,1)+40*(1-pow(1-clip((t-3.3)/0.6,0,1),2))'[v]",
		audio: steady(6),
	}
	// FilmPushSubject: the camera pushes slowly into the wall of cards (1.5x
	// over 0.5-3.0 s) while a card at the centre of the frame (a frame of the
	// test pattern) grows from 40 to 120 px wide (3x), flying at the lens
	// (as Stampede's rocket stage growing 5.4x while the frame grows about
	// 3x at 20.8-21.8 s). The push is the frame's, with its factor; the card
	// grows faster.
	FilmPushSubject = Film{
		Name: "push-subject", Duration: 4, FPS: 25, HasAudio: true,
		Moves: []Span{{0.5, 3}},
		video: wall("p", 100) + ",zoompan=d=1:s=320x180:fps=25:z='1.2+0.6*" + ease(0.5, 3) + "'" +
			":x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2'[w];" +
			"testsrc=s=160x120:r=25:d=4,scale=w='2*trunc(20*(1+2*" + easeT(0.5, 3) + "))':h=-2:eval=frame[c];" +
			"[w][c]overlay=x='160-overlay_w/2':y='90-overlay_h/2':eval=frame:shortest=1,trim=duration=4[v]",
		audio: steady(4),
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
	// FilmPanelJump: a dark card with a small caption holds; at 1.5 s a
	// slate panel with three lines of grey text lands in one frame over the
	// right half (a quarter of the frame), and at 3.5 s it goes in one frame
	// (as Codex's Finder window landing at 16.833 s and its phone thread
	// swapping at 45.933 s). The picture changes too much in that frame to
	// pass as a step of ink, too little to be a cut: each gets a row, the
	// second a leaving one.
	FilmPanelJump = Film{
		Name: "panel-jump", Duration: 5, FPS: 25, HasAudio: true,
		video: fmt.Sprintf(card, 5.0) +
			",drawtext=fontfile=" + fontFile + ":text='Inbox':fontsize=14:fontcolor=0xc0c0c0:x=16:y=16" +
			",drawbox=x=160:y=45:w=160:h=90:color=0x2c3138:t=fill:enable='between(t,1.5,3.5-0.001)'" +
			",drawtext=fontfile=" + fontFile + ":text='Finder':fontsize=14:fontcolor=0xa0a0a0:x=172:y=56:enable='between(t,1.5,3.5-0.001)'" +
			",drawtext=fontfile=" + fontFile + ":text='Documents':fontsize=14:fontcolor=0xa0a0a0:x=172:y=82:enable='between(t,1.5,3.5-0.001)'" +
			",drawtext=fontfile=" + fontFile + ":text='Downloads':fontsize=14:fontcolor=0xa0a0a0:x=172:y=108:enable='between(t,1.5,3.5-0.001)'[v]",
		audio: steady(5),
	}
	// FilmMenuDim: on a light ground an editor (a dark panel of grey text
	// lines, a quarter of the frame) holds; at 1.5 s, in one frame, the editor dims to under half
	// its brightness and a small dark menu reading 'Render...' opens over
	// it, and at 3.0 s the menu closes as the editor brightens back (as
	// Codex's Render menu at 21.3-22.333 s). The dimming takes away more
	// edges than the menu brings, yet the menu arrives; it goes at 3.0 s.
	FilmMenuDim = Film{
		Name: "menu-dim", Duration: 4.5, FPS: 25, HasAudio: true,
		video: "color=c=0xdde2e6:" + size + ":d=4.5" +
			",drawbox=x=100:y=40:w=150:h=100:color=0x303438:t=fill" +
			menuLines() +
			",drawbox=x=100:y=40:w=150:h=100:color=black@0.6:t=fill:enable='between(t,1.5,3.0-0.001)'" +
			",drawbox=x=108:y=46:w=90:h=22:color=0x1c1c1e:t=fill:enable='between(t,1.5,3.0-0.001)'" +
			",drawtext=fontfile=" + fontFile + ":text='Render...':fontsize=14:fontcolor=white:x=114:y=50:enable='between(t,1.5,3.0-0.001)'[v]",
		audio: steady(4.5),
	}
)

// menuLines draws FilmMenuDim's editor text: six grey lines.
func menuLines() string {
	s := ""
	for i, l := range []string{"Compositions", "ProjectLaunch", "1080x1920, 30 FPS", "Duration 00:05", "My Comp", "Sequence"} {
		s += fmt.Sprintf(",drawtext=fontfile=%s:text='%s':fontsize=10:fontcolor=0x8a8e94:x=110:y=%d", fontFile, strings.ReplaceAll(l, ":", "\\:"), 74+i*11)
	}
	return s
}
