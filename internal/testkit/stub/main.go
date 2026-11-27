// Command stub stands in for an outside program in tests (see
// testkit.Env.FakeProgram). Copied as <name>.exe, it reads <name>.stub next to
// itself: the first line is its exit code, the rest is what it prints on
// stdout. It appends its arguments, one call per line, to <name>.args.
package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	exe, err := os.Executable()
	if err != nil {
		os.Exit(99)
	}
	base := strings.TrimSuffix(exe, filepath.Ext(exe))
	if f, err := os.OpenFile(base+".args", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		f.WriteString(strings.Join(os.Args[1:], " ") + "\n")
		f.Close()
	}
	b, err := os.ReadFile(base + ".stub")
	if err != nil {
		os.Exit(98)
	}
	code, out, _ := strings.Cut(string(b), "\n")
	os.Stdout.WriteString(out)
	n, _ := strconv.Atoi(code)
	os.Exit(n)
}
