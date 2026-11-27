package e2e

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// The commands the CLI lists name a local film by its full path with
// forward slashes, which every shell (Git Bash, PowerShell, cmd) passes on
// as written: Git Bash drops the backslashes of an unquoted Windows path.
func TestListedCommandsNameALocalFilmWithForwardSlashes(t *testing.T) {
	e := testkit.New(t)
	film := testkit.FilmCuts.Path(t)
	p := prepare(t, e, film)
	slashed := filepath.ToSlash(film)
	next := strings.Join(p.Next, "\n")
	if !strings.Contains(next, "retake-video frames "+slashed+" 1") || !strings.Contains(next, "retake-video validate "+slashed) {
		t.Errorf("next steps should name the film as %s:\n%s", slashed, next)
	}
	cmd := regexp.MustCompile(`retake-video [a-z]+ (\S+)`)
	for _, m := range cmd.FindAllStringSubmatch(readTask(t, p), -1) {
		if strings.Contains(m[1], `\`) {
			t.Errorf("the task file names the film %s in %q, with backslashes", m[1], m[0])
		}
	}
	// The forward-slash form opens the same film.
	if r := e.MustRun("scenes", slashed); !strings.Contains(r.Stdout, p.Key.ID) {
		t.Errorf("scenes %s should open film %s:\n%s", slashed, p.Key.ID, r.Stdout)
	}
}

// A Windows path whose backslashes a shell removed (C:\films\a.mp4 typed
// unquoted in Git Bash arrives as C:filmsa.mp4) is refused with what to do.
func TestAPathStrippedOfItsBackslashesSaysToQuoteIt(t *testing.T) {
	e := testkit.New(t)
	r := e.Run("scenes", "C:filmslaunch.mp4")
	if r.Code != 1 || !strings.Contains(r.Stdout, "backslashes") || !strings.Contains(r.Stdout, "quotes") || !strings.Contains(r.Stdout, "forward slashes") {
		t.Errorf("exit %d, stdout %s: want an error saying to quote the path or use forward slashes", r.Code, r.Stdout)
	}
	if r := e.Run("scenes", "no-such-film.mp4"); r.Code != 1 || strings.Contains(r.Stdout, "backslashes") {
		t.Errorf("a plain missing file: %s, want no word of backslashes", r.Stdout)
	}
}
