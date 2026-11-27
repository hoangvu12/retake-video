// Package e2e tests retake-video through its executable only.
package e2e

import (
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

func TestMain(m *testing.M) { testkit.Main(m) }

func TestUnknownCommandPrintsUsageAndFails(t *testing.T) {
	e := testkit.Fresh(t)
	r := e.Run("frobnicate")
	if r.Code != 1 {
		t.Fatalf("exit %d, want 1", r.Code)
	}
	if !strings.Contains(r.Stderr, "usage") || !strings.Contains(r.Stderr, "frobnicate") {
		t.Fatalf("stderr should name the command and show usage:\n%s", r.Stderr)
	}
	var out struct{ Error string }
	r.Decode(t, &out)
	if !strings.Contains(out.Error, "frobnicate") {
		t.Fatalf("stdout error should name the command: %q", out.Error)
	}
}

func TestNoCommandPrintsUsageAndFails(t *testing.T) {
	e := testkit.Fresh(t)
	r := e.Run()
	if r.Code != 1 || !strings.Contains(r.Stderr, "usage: retake-video <command>") || !strings.Contains(r.Stderr, "doctor") {
		t.Fatalf("exit %d, stderr:\n%s", r.Code, r.Stderr)
	}
}
