package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

type configOut struct {
	ConfigFile string `json:"configFile"`
	Work       string `json:"work"`
	WorkSource string `json:"workSource"`
}

func TestConfigWorkPersistsAndConfigPrintsItBack(t *testing.T) {
	e := testkit.Fresh(t)
	want := filepath.Join(t.TempDir(), "my work")
	set := testkit.JSON[configOut](e, "config", "work", want)
	if set.Work != want {
		t.Fatalf("config work answered %q, want %q", set.Work, want)
	}
	got := testkit.JSON[configOut](e, "config")
	if got.Work != want || got.WorkSource != "config" {
		t.Fatalf("config printed %+v, want work %q from config", got, want)
	}
	if !strings.HasPrefix(got.ConfigFile, e.ConfigDir) {
		t.Fatalf("config file %q is not under the overridden config dir %q", got.ConfigFile, e.ConfigDir)
	}
	if _, err := os.Stat(got.ConfigFile); err != nil {
		t.Fatalf("config file not written: %v", err)
	}
}

func TestConfigWorkStoresAnAbsolutePath(t *testing.T) {
	e := testkit.Fresh(t)
	testkit.JSON[configOut](e, "config", "work", "films")
	got := testkit.JSON[configOut](e, "config")
	if want := filepath.Join(e.Dir, "films"); got.Work != want {
		t.Fatalf("work %q, want %q", got.Work, want)
	}
}

func TestConfigDefaultsToWorkFolderBesideTheUser(t *testing.T) {
	e := testkit.Fresh(t)
	got := testkit.JSON[configOut](e, "config")
	if want := filepath.Join(e.Dir, "work"); got.Work != want || got.WorkSource != "default" {
		t.Fatalf("got %+v, want default work %q", got, want)
	}
}

func TestAWorkFolderTheCLIMakesInARepoIsNeverStaged(t *testing.T) {
	e := testkit.Fresh(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = e.Dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	git("init", "-q")
	r := e.MustRun("scenes", testkit.FilmCuts.Path(t))
	var s scenesOut
	r.Decode(t, &s)
	if !strings.HasPrefix(s.Folder, filepath.Join(e.Dir, "work")) {
		t.Fatalf("film folder %s is not in the repo's work folder", s.Folder)
	}
	if st := git("status", "--porcelain", "--untracked-files=all"); st != "" {
		t.Errorf("the work folder shows in git status:\n%s", st)
	}
	git("add", "--all")
	if staged := git("diff", "--cached", "--name-only"); staged != "" {
		t.Errorf("git add --all staged:\n%s", staged)
	}
}

func TestAWorkFolderThatAlreadyExistsIsLeftAlone(t *testing.T) {
	e := testkit.New(t)
	if err := os.MkdirAll(e.Work, 0o755); err != nil {
		t.Fatal(err)
	}
	e.MustRun("scenes", testkit.FilmCuts.Path(t))
	if _, err := os.Stat(filepath.Join(e.Work, ".gitignore")); err == nil {
		t.Errorf("a .gitignore was added to a work folder the CLI did not make")
	}
}

func TestConfigMisusePrintsUsageAndFails(t *testing.T) {
	e := testkit.Fresh(t)
	for _, args := range [][]string{{"config", "work"}, {"config", "colour", "red"}, {"config", "work", "a", "b"}} {
		r := e.Run(args...)
		if r.Code != 1 || !strings.Contains(r.Stderr, "usage: retake-video config") {
			t.Errorf("%v: exit %d, stderr:\n%s", args, r.Code, r.Stderr)
		}
	}
}
