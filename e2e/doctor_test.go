package e2e

import (
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type check struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Path    string `json:"path"`
	Version string `json:"version"`
	Install string `json:"install"`
}

type doctorOut struct {
	OK     bool    `json:"ok"`
	Checks []check `json:"checks"`
	Work   struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	} `json:"work"`
}

func (d doctorOut) check(t *testing.T, name string) check {
	t.Helper()
	for _, c := range d.Checks {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("doctor has no %q check: %+v", name, d.Checks)
	return check{}
}

func TestDoctorReportsFFmpegFFprobeAndWorkFolder(t *testing.T) {
	e := testkit.New(t)
	d := testkit.JSON[doctorOut](e, "doctor")
	if !d.OK {
		t.Fatalf("doctor not ok: %+v", d)
	}
	for _, name := range []string{"ffmpeg", "ffprobe"} {
		c := d.check(t, name)
		if !c.OK || c.Path == "" || !strings.Contains(c.Version, ".") {
			t.Errorf("%s check: %+v", name, c)
		}
	}
	if d.Work.Path != e.Work || d.Work.Source != "config" {
		t.Errorf("work %+v, want %q from config", d.Work, e.Work)
	}
}

func TestDoctorNamesAMissingProgramWithAnInstallCommand(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg")
	r := e.Run("doctor")
	if r.Code != 1 {
		t.Fatalf("exit %d, want 1", r.Code)
	}
	var d doctorOut
	r.Decode(t, &d)
	if d.OK {
		t.Fatal("doctor ok with ffprobe missing")
	}
	if c := d.check(t, "ffmpeg"); !c.OK {
		t.Errorf("ffmpeg should still be found: %+v", c)
	}
	c := d.check(t, "ffprobe")
	if c.OK || !strings.Contains(c.Install, "winget install") {
		t.Errorf("ffprobe check: %+v", c)
	}
	if !strings.Contains(r.Stderr, "ffprobe") || !strings.Contains(r.Stderr, c.Install) {
		t.Errorf("stderr should name ffprobe and its install command:\n%s", r.Stderr)
	}
}
