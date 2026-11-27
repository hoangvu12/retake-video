package e2e

import (
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hoangvu12/retake-video/internal/testkit"
)

// notBuiltYet are commands the README documents whose tickets have not
// landed: validate (#6) and report (#7). Delete each name once its command
// is registered.
var notBuiltYet = []string{"validate", "report"}

// readmeCommands are the commands the README's command reference documents,
// one "### `retake-video <name> ...`" heading each.
func readmeCommands(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatalf("reading the README: %v", err)
	}
	var names []string
	for _, m := range regexp.MustCompile("(?m)^### `retake-video ([a-z-]+)").FindAllStringSubmatch(string(b), -1) {
		names = append(names, m[1])
	}
	if len(names) == 0 {
		t.Fatal("the README has no command reference headings (### `retake-video <name> ...`)")
	}
	return names
}

// usageCommands are the commands `retake-video` with no arguments lists.
func usageCommands(t *testing.T) []string {
	t.Helper()
	r := testkit.Fresh(t).Run()
	var names []string
	for _, m := range regexp.MustCompile(`(?m)^  ([a-z-]+) `).FindAllStringSubmatch(r.Stderr, -1) {
		names = append(names, m[1])
	}
	if len(names) == 0 {
		t.Fatalf("no commands in the usage text:\n%s", r.Stderr)
	}
	return names
}

func TestEveryCommandInTheReadmeExists(t *testing.T) {
	have := usageCommands(t)
	for _, n := range readmeCommands(t) {
		if !slices.Contains(have, n) && !slices.Contains(notBuiltYet, n) {
			t.Errorf("the README documents %q, but retake-video has no such command (usage lists %v)", n, have)
		}
	}
}

func TestEveryCommandIsInTheReadme(t *testing.T) {
	doc := readmeCommands(t)
	for _, n := range usageCommands(t) {
		if !slices.Contains(doc, n) {
			t.Errorf("retake-video has a %q command that the README's command reference leaves out", n)
		}
	}
}
