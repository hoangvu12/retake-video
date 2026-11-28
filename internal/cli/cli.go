// Package cli dispatches retake-video commands and enforces the output
// contract: JSON on stdout, human notes on stderr, exit 0 on success and 1 on
// failure.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// command is one retake-video subcommand.
type command struct {
	usage string // argument synopsis, e.g. "[work <path>]"
	help  string // one line
	run   func(c *Ctx, args []string) (any, error)
}

// commands is the registry. Each command file adds itself in an init func.
var commands = map[string]command{}

func register(name string, c command) { commands[name] = c }

// Ctx is what a command gets: a place for human notes.
type Ctx struct {
	stderr io.Writer
}

// Note writes a human note to stderr.
func (c *Ctx) Note(format string, a ...any) {
	fmt.Fprintf(c.stderr, format+"\n", a...)
}

// printer is a result that writes its own JSON, e.g. one line per item of a
// long list, rather than indented.
type printer interface{ print(w io.Writer) error }

// usageError marks a failure that should print the usage text.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func usagef(format string, a ...any) error { return usageError{fmt.Sprintf(format, a...)} }

// Run runs one command line and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	ctx := &Ctx{stderr: stderr}
	if len(args) == 0 {
		return fail(stdout, stderr, usagef("no command given"), "")
	}
	name := args[0]
	if name == "--help" || name == "-h" || name == "help" {
		return help(stdout, stderr)
	}
	cmd, ok := commands[name]
	if !ok {
		return fail(stdout, stderr, usagef("unknown command %q", name), "")
	}
	res, err := cmd.run(ctx, args[1:])
	if err != nil && res == nil {
		return fail(stdout, stderr, err, name)
	}
	// A command may return a result together with an error: the result is
	// still printed, and the error makes the exit code 1. A result that
	// prints itself (compactly) does so.
	var encErr error
	if pr, ok := res.(printer); ok {
		encErr = pr.print(stdout)
	} else {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		encErr = enc.Encode(res)
	}
	if encErr != nil {
		fmt.Fprintln(stderr, "error:", encErr)
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func fail(stdout, stderr io.Writer, err error, name string) int {
	fmt.Fprintln(stderr, "error:", err)
	var ue usageError
	if errors.As(err, &ue) {
		fmt.Fprint(stderr, usage(name))
	}
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	fmt.Fprintln(stdout, string(b))
	return 1
}

// help prints the usage of every command (stderr) and, as JSON on stdout,
// the usage line and each command's arguments and help.
func help(stdout, stderr io.Writer) int {
	fmt.Fprint(stderr, usage(""))
	cmds := map[string]string{}
	for n, c := range commands {
		cmds[n] = strings.TrimSpace(c.usage + ": " + c.help)
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{"usage": "retake-video <command> [arguments]", "commands": cmds}); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

// usage returns the usage text for one command, or for all when name is "".
func usage(name string) string {
	var b strings.Builder
	if c, ok := commands[name]; ok {
		fmt.Fprintf(&b, "usage: retake-video %s %s\n  %s\n", name, c.usage, c.help)
		return b.String()
	}
	b.WriteString("usage: retake-video <command> [arguments]\n\ncommands:\n")
	names := make([]string, 0, len(commands))
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(&b, "  %-8s %s\n", n, commands[n].help)
	}
	return b.String()
}
