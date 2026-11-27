// Package ff wraps the ffmpeg and ffprobe programs.
package ff

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// Info is what ffprobe says about a film.
type Info struct {
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	FPS      float64 `json:"fps"`
	Duration float64 `json:"durationSeconds"`
	HasAudio bool    `json:"hasAudio"`
}

// Available reports whether ffmpeg and ffprobe are on PATH.
func Available() (ffmpeg, ffprobe string) {
	ffmpeg, _ = exec.LookPath("ffmpeg")
	ffprobe, _ = exec.LookPath("ffprobe")
	return
}

func run(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, failed(name, args, err, errb.String())
	}
	return out.Bytes(), nil
}

// CouldNotStart is the error when a program on PATH fails to start (a file
// that is no program, or a build missing a DLL), naming it and doctor.
func CouldNotStart(name string, err error) error {
	return fmt.Errorf("%s could not start (%v); run retake-video doctor to check it", name, err)
}

// NotStarted says whether err, with the program's stderr, is a program that
// never got going: it failed to start, or Windows ended it while loading
// (an NTSTATUS error code, 0xC0000000 or above, such as 0xc0000135 for a
// missing DLL) before it printed anything.
func NotStarted(err error, stderr string) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return true
	}
	return uint32(ee.ExitCode()) >= 0xC0000000 && strings.TrimSpace(stderr) == ""
}

// failed is the error for name args failing with err and stderr.
func failed(name string, args []string, err error, stderr string) error {
	if NotStarted(err, stderr) {
		return CouldNotStart(name, err)
	}
	return fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr))
}

// Probe reads size, frame rate, duration and whether the film has sound.
func Probe(src string) (Info, error) {
	out, err := run("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
		"stream=width,height,avg_frame_rate,r_frame_rate:format=duration", "-of", "json", src)
	if err != nil {
		return Info{}, err
	}
	var j struct {
		Streams []struct {
			Width, Height int
			Avg           string `json:"avg_frame_rate"`
			R             string `json:"r_frame_rate"`
		}
		Format struct{ Duration string }
	}
	if err := json.Unmarshal(out, &j); err != nil || len(j.Streams) == 0 {
		return Info{}, fmt.Errorf("ffprobe found no video stream in %s", src)
	}
	s := j.Streams[0]
	fps := rate(s.Avg)
	if fps <= 0 || fps > 240 {
		fps = rate(s.R)
	}
	dur, _ := strconv.ParseFloat(j.Format.Duration, 64)
	a, _ := run("ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=index", "-of", "csv=p=0", src)
	return Info{Width: s.Width, Height: s.Height, FPS: fps, Duration: dur, HasAudio: len(bytes.TrimSpace(a)) > 0}, nil
}

func rate(r string) float64 {
	p := strings.Split(r, "/")
	if len(p) != 2 {
		f, _ := strconv.ParseFloat(r, 64)
		return f
	}
	n, _ := strconv.ParseFloat(p[0], 64)
	d, _ := strconv.ParseFloat(p[1], 64)
	if d == 0 {
		return 0
	}
	return n / d
}

// Frames decodes every frame of the first video stream at w×h, as gray (ch=1) or rgb24 (ch=3).
func Frames(src string, w, h, ch int) ([][]byte, error) {
	return frames(src, fmt.Sprintf("scale=%d:%d", w, h), w, h, ch)
}

// FramesAt decodes the first video stream at a constant fps, so frame i
// shows the film at i/fps even when the source has a variable frame rate
// (screen recordings). On a constant-rate source at the same fps it gives
// the same frames as Frames.
func FramesAt(src string, fps float64, w, h, ch int) ([][]byte, error) {
	return frames(src, fmt.Sprintf("fps=%s,scale=%d:%d", strconv.FormatFloat(fps, 'f', -1, 64), w, h), w, h, ch)
}

// EachFrameAt decodes like FramesAt but hands each frame to fn as it
// arrives, so a long film never sits in memory whole. fn must not keep the
// slice.
func EachFrameAt(src string, fps float64, w, h, ch int, fn func(i int, frame []byte)) error {
	return EachFrame(src, fmt.Sprintf("fps=%s,scale=%d:%d", strconv.FormatFloat(fps, 'f', -1, 64), w, h), w, h, ch, fn)
}

// EachFrame decodes the first video stream through the filtergraph vf,
// which must give w×h frames, handing each to fn as it arrives (fn must not
// keep the slice).
func EachFrame(src, vf string, w, h, ch int, fn func(i int, frame []byte)) error {
	pix := "gray"
	if ch == 3 {
		pix = "rgb24"
	}
	args := []string{"-v", "error", "-i", src, "-map", "0:v:0", "-vf", vf, "-pix_fmt", pix, "-f", "rawvideo", "-"}
	cmd := exec.Command("ffmpeg", args...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return CouldNotStart("ffmpeg", err)
	}
	buf := make([]byte, w*h*ch)
	var readErr error
	for i := 0; ; i++ {
		_, err := io.ReadFull(out, buf)
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			// The end of ffmpeg's output (a half frame is dropped, as in
			// FramesAt); it is the end of the film only if ffmpeg exits
			// cleanly, which Wait says.
			break
		}
		if err != nil {
			// A failed read: stop ffmpeg, which may be blocked writing.
			readErr = err
			cmd.Process.Kill()
			break
		}
		fn(i, buf)
	}
	err = cmd.Wait()
	if readErr != nil {
		return fmt.Errorf("reading frames from ffmpeg %s: %v (ffmpeg: %v: %s)", strings.Join(args, " "), readErr, err, strings.TrimSpace(errb.String()))
	}
	if err != nil {
		return failed("ffmpeg", args, err, errb.String())
	}
	return nil
}

func frames(src, vf string, w, h, ch int) ([][]byte, error) {
	pix := "gray"
	if ch == 3 {
		pix = "rgb24"
	}
	out, err := run("ffmpeg", "-v", "error", "-i", src, "-map", "0:v:0", "-vf", vf,
		"-pix_fmt", pix, "-f", "rawvideo", "-")
	if err != nil {
		return nil, err
	}
	n := w * h * ch
	var frames [][]byte
	for i := 0; i+n <= len(out); i += n {
		frames = append(frames, out[i:i+n])
	}
	return frames, nil
}

// Audio decodes the mix to mono float32 samples at sr Hz.
func Audio(src string, sr int) ([]float32, error) {
	out, err := run("ffmpeg", "-v", "error", "-i", src, "-map", "0:a:0", "-ac", "1", "-ar", strconv.Itoa(sr), "-f", "f32le", "-")
	if err != nil {
		return nil, err
	}
	s := make([]float32, len(out)/4)
	for i := range s {
		b := out[i*4 : i*4+4]
		s[i] = math.Float32frombits(uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24)
	}
	return s, nil
}

// Loudness returns the integrated loudness (LUFS) and true peak (dBTP) of the mix.
func Loudness(src string) (lufs, peak float64, err error) {
	cmd := exec.Command("ffmpeg", "-hide_banner", "-nostats", "-i", src, "-map", "0:a:0", "-af", "ebur128=peak=true", "-f", "null", "-")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err = cmd.Run(); err != nil {
		return 0, 0, failed("ffmpeg", cmd.Args[1:], err, errb.String())
	}
	txt := errb.String()
	if i := strings.LastIndex(txt, "Summary:"); i >= 0 {
		txt = txt[i:]
	}
	lufs = field(txt, "I:")
	peak = field(txt, "Peak:")
	return lufs, peak, nil
}

func field(txt, key string) float64 {
	i := strings.Index(txt, key)
	if i < 0 {
		return 0
	}
	f := strings.Fields(txt[i+len(key):])
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseFloat(f[0], 64)
	return v
}

// seekTo is the seek time that lands on frame k of a film at fps: half a
// frame early, so rounding never carries the seek past the frame's own
// time (ffmpeg returns the first frame at or after the seek time).
func seekTo(fps float64, k int) string {
	return strconv.FormatFloat(max(0, (float64(k)-0.5)/fps), 'f', 6, 64)
}

// Still writes frame k of a film at fps to dst as JPEG, width w (height
// keeps the aspect).
func Still(src string, fps float64, k, w int, dst string) error {
	_, err := run("ffmpeg", "-v", "error", "-y", "-ss", seekTo(fps, k), "-i", src, "-map", "0:v:0",
		"-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:-2", w), "-q:v", "3", dst)
	return err
}

// Frame decodes frame k of a film at fps at full size, as rgb24 rows of
// width w and height h (the film's size from Probe).
func Frame(src string, fps float64, k, w, h int) ([]byte, error) {
	out, err := run("ffmpeg", "-v", "error", "-ss", seekTo(fps, k), "-i", src, "-map", "0:v:0",
		"-frames:v", "1", "-vf", fmt.Sprintf("scale=%d:%d", w, h), "-pix_fmt", "rgb24", "-f", "rawvideo", "-")
	if err != nil {
		return nil, err
	}
	if len(out) < w*h*3 {
		return nil, fmt.Errorf("ffmpeg gave no frame %d of %s", k, src)
	}
	return out[:w*h*3], nil
}

// Clip writes a silent MP4 of [from, to) to dst.
func Clip(src string, from, to float64, w int, dst string) error {
	_, err := run("ffmpeg", "-v", "error", "-y", "-ss", fmt.Sprintf("%.3f", from), "-i", src, "-t", fmt.Sprintf("%.3f", to-from),
		"-map", "0:v:0", "-an", "-vf", fmt.Sprintf("scale=%d:-2", w), "-c:v", "libx264", "-preset", "veryfast", "-crf", "20",
		"-pix_fmt", "yuv420p", "-movflags", "+faststart", dst)
	return err
}
