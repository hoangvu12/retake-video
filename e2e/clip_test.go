package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type clipOut struct {
	Scene   int     `json:"scene"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
	Seconds float64 `json:"seconds"`
	Path    string  `json:"path"`
}

// probe asks ffprobe for the streams' kinds and the video's duration.
func probe(t *testing.T, path string) (kinds []string, seconds float64) {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=codec_type:format=duration",
		"-of", "default=nw=1", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	for _, line := range strings.Fields(string(out)) {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "codec_type":
			kinds = append(kinds, v)
		case "duration":
			seconds, _ = strconv.ParseFloat(v, 64)
		}
	}
	return kinds, seconds
}

func TestRerunsReuseClipsAndStillsUntilTheSourceChanges(t *testing.T) {
	e := testkit.New(t)
	src := filepath.Join(t.TempDir(), "film.mp4")
	b, err := os.ReadFile(testkit.FilmCuts.Path(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, b, 0o644); err != nil {
		t.Fatal(err)
	}
	clip := testkit.JSON[clipOut](e, "clip", src, "2")
	frames := testkit.JSON[framesOut](e, "frames", src, "2")
	clipAt, _ := os.Stat(clip.Path)
	stillAt, _ := os.Stat(frames.Frames[0].Path)

	if again := testkit.JSON[clipOut](e, "clip", src, "2"); again.Path != clip.Path {
		t.Fatalf("rerun clip at %s, first at %s", again.Path, clip.Path)
	}
	if st, _ := os.Stat(clip.Path); !st.ModTime().Equal(clipAt.ModTime()) {
		t.Errorf("unchanged source: clip was rewritten")
	}

	// Touch the source: everything is made again, and the record starts over.
	later := clipAt.ModTime().Add(time.Minute)
	if err := os.Chtimes(src, later, later); err != nil {
		t.Fatal(err)
	}
	testkit.JSON[clipOut](e, "clip", src, "2")
	if st, _ := os.Stat(clip.Path); st.ModTime().Equal(clipAt.ModTime()) {
		t.Errorf("changed source: clip was reused")
	}
	testkit.JSON[framesOut](e, "frames", src, "3")
	if rec := readRequested(t, filmFolder(t, e, src)); len(rec.Frames) != 8 || rec.Frames[0].Seconds < 4-0.04 {
		t.Errorf("after a source change the record should hold only scene 3's 8 frames, got %+v", rec.Frames)
	}
	testkit.JSON[framesOut](e, "frames", src, "2")
	if st, _ := os.Stat(frames.Frames[0].Path); st.ModTime().Equal(stillAt.ModTime()) {
		t.Errorf("changed source: still was reused")
	}
}

func TestClipIsASilentMP4OfTheScene(t *testing.T) {
	e := testkit.New(t)
	for _, f := range []testkit.Film{testkit.FilmCuts, testkit.FilmFade} {
		t.Run(f.Name, func(t *testing.T) {
			s := scenesOf(t, e, f.Path(t))
			for _, sc := range s.Scenes {
				out := testkit.JSON[clipOut](e, "clip", f.Path(t), strconv.Itoa(sc.Index))
				if out.Scene != sc.Index || !strings.HasSuffix(strings.ToLower(out.Path), ".mp4") {
					t.Fatalf("clip %+v for scene %d", out, sc.Index)
				}
				kinds, d := probe(t, out.Path)
				if strings.Join(kinds, ",") != "video" {
					t.Errorf("scene %d clip has streams %v, want video only", sc.Index, kinds)
				}
				if !near(d, sc.End-sc.Start, f.Frame()) {
					t.Errorf("scene %d clip lasts %.3f s, want %.3f within a frame", sc.Index, d, sc.End-sc.Start)
				}
			}
		})
	}
}
