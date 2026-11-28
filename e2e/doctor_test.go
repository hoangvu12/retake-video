package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type check struct {
	Name      string   `json:"name"`
	OK        bool     `json:"ok"`
	Path      string   `json:"path"`
	Version   string   `json:"version"`
	Install   string   `json:"install"`
	NeededFor []string `json:"neededFor"`
	Problem   string   `json:"problem"`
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

// cantStart is the exit code Windows gives a program that cannot start
// because a DLL it needs is missing (STATUS_DLL_NOT_FOUND, 0xc0000135); it
// prints nothing.
const cantStart = "3221225781"

// A program on PATH that cannot start (a build missing its DLLs) fails
// doctor: doctor runs it, not only looks for it.
func TestDoctorFailsAnFFmpegThatCannotStart(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffprobe")
	e.FakeProgram("ffmpeg", mustAtoi(t, cantStart), "")
	r := e.Run("doctor")
	if r.Code != 1 {
		t.Fatalf("exit %d, want 1\n%s", r.Code, r.Stdout)
	}
	var d doctorOut
	r.Decode(t, &d)
	c := d.check(t, "ffmpeg")
	if d.OK || c.OK || !strings.Contains(c.Problem, "could not start") || !strings.Contains(strings.ToLower(c.Problem), "0xc0000135") {
		t.Errorf("ffmpeg check: %+v (doctor ok %v)", c, d.OK)
	}
	if p := d.check(t, "ffprobe"); !p.OK {
		t.Errorf("ffprobe should pass: %+v", p)
	}
	if !strings.Contains(r.Stderr, "ffmpeg") || !strings.Contains(r.Stderr, "could not start") {
		t.Errorf("stderr should say ffmpeg could not start:\n%s", r.Stderr)
	}
}

// A file named ffprobe.exe that is no program at all fails at start.
func TestDoctorFailsAnFFprobeThatIsNoProgram(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg")
	if err := os.WriteFile(filepath.Join(*e.Path, "ffprobe.exe"), []byte("not a program"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := e.Run("doctor")
	var d doctorOut
	r.Decode(t, &d)
	if c := d.check(t, "ffprobe"); r.Code != 1 || c.OK || !strings.Contains(c.Problem, "could not start") {
		t.Errorf("exit %d, ffprobe check: %+v", r.Code, c)
	}
}

// When ffprobe or ffmpeg cannot start during a film command, the error says
// so and points to doctor, not at an empty ffmpeg message.
func TestFilmCommandsSayFFmpegCouldNotStart(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	e.OnlyPrograms("ffmpeg")
	e.FakeProgram("ffprobe", mustAtoi(t, cantStart), "")
	r := e.Run("scenes", film)
	if r.Code != 1 || !strings.Contains(r.Stdout, "ffprobe could not start") || !strings.Contains(r.Stdout, "retake-video doctor") {
		t.Errorf("exit %d, stdout:\n%s", r.Code, r.Stdout)
	}
	e2 := testkit.New(t)
	e2.OnlyPrograms("ffprobe")
	e2.FakeProgram("ffmpeg", mustAtoi(t, cantStart), "")
	r = e2.Run("scenes", film)
	if r.Code != 1 || !strings.Contains(r.Stdout, "ffmpeg could not start") || !strings.Contains(r.Stdout, "retake-video doctor") {
		t.Errorf("exit %d, stdout:\n%s", r.Code, r.Stdout)
	}
}

func mustAtoi(t *testing.T, s string) int {
	t.Helper()
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Node and HyperFrames are only needed by the remake and rebuild skills, so
// their absence is reported without failing doctor.
func TestDoctorReportsMissingNodeWithoutFailing(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg", "ffprobe")
	r := e.MustRun("doctor")
	var d doctorOut
	r.Decode(t, &d)
	if !d.OK {
		t.Fatalf("doctor not ok without node: %+v", d)
	}
	node := d.check(t, "node")
	if node.OK || !strings.Contains(node.Install, "winget install") || strings.Join(node.NeededFor, ",") != "remake,rebuild" {
		t.Errorf("node check: %+v", node)
	}
	hf := d.check(t, "hyperframes")
	if hf.OK || hf.Problem == "" || strings.Join(hf.NeededFor, ",") != "remake,rebuild" {
		t.Errorf("hyperframes check: %+v", hf)
	}
	if !strings.Contains(r.Stderr, "node") || !strings.Contains(r.Stderr, "remake") || !strings.Contains(r.Stderr, node.Install) {
		t.Errorf("stderr should name node, the skills that need it and its install command:\n%s", r.Stderr)
	}
}

func TestDoctorRejectsNodeOlderThan22(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg", "ffprobe")
	e.FakeProgram("node", 0, "v20.11.1\n")
	r := e.MustRun("doctor")
	var d doctorOut
	r.Decode(t, &d)
	node := d.check(t, "node")
	if node.OK || node.Version != "20.11.1" || !strings.Contains(node.Problem, "22") || node.Install == "" {
		t.Errorf("node check: %+v", node)
	}
	if hf := d.check(t, "hyperframes"); hf.OK {
		t.Errorf("hyperframes ready on node 20: %+v", hf)
	}
	if !strings.Contains(r.Stderr, "20.11.1") {
		t.Errorf("stderr should give the old version:\n%s", r.Stderr)
	}
}

func TestDoctorFindsHyperFramesWithoutDownloadingIt(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg", "ffprobe")
	e.FakeProgram("node", 0, "v22.3.0\n")
	calls := e.FakeProgram("npx", 0, "0.9.102\n")
	d := testkit.JSON[doctorOut](e, "doctor")
	if node := d.check(t, "node"); !node.OK || node.Version != "22.3.0" {
		t.Errorf("node check: %+v", node)
	}
	if hf := d.check(t, "hyperframes"); !hf.OK || hf.Version != "0.9.102" || hf.Problem != "" {
		t.Errorf("hyperframes check: %+v", hf)
	}
	// npx must not fetch the package: doctor only looks at what is cached.
	c := calls()
	if len(c) != 1 || !strings.Contains(c[0], "--no-install") || !strings.Contains(c[0], "hyperframes") {
		t.Errorf("npx calls %q, want one hyperframes call with --no-install", c)
	}
}

func TestDoctorSaysHowToFetchHyperFramesWhenNpxHasNotCachedIt(t *testing.T) {
	e := testkit.New(t)
	e.OnlyPrograms("ffmpeg", "ffprobe")
	e.FakeProgram("node", 0, "v24.1.0\n")
	e.FakeProgram("npx", 1, "")
	r := e.MustRun("doctor")
	var d doctorOut
	r.Decode(t, &d)
	if !d.OK {
		t.Fatalf("doctor not ok without hyperframes: %+v", d)
	}
	hf := d.check(t, "hyperframes")
	if hf.OK || hf.Problem == "" || !strings.Contains(hf.Install, "npx") || !strings.Contains(hf.Install, "hyperframes") {
		t.Errorf("hyperframes check: %+v", hf)
	}
	if !strings.Contains(r.Stderr, "hyperframes") || !strings.Contains(r.Stderr, hf.Install) {
		t.Errorf("stderr should name hyperframes and how to fetch it:\n%s", r.Stderr)
	}
}
