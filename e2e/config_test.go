package e2e

import (
	"os"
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

func TestConfigMisusePrintsUsageAndFails(t *testing.T) {
	e := testkit.Fresh(t)
	for _, args := range [][]string{{"config", "work"}, {"config", "colour", "red"}, {"config", "work", "a", "b"}} {
		r := e.Run(args...)
		if r.Code != 1 || !strings.Contains(r.Stderr, "usage: retake-video config") {
			t.Errorf("%v: exit %d, stderr:\n%s", args, r.Code, r.Stderr)
		}
	}
}
