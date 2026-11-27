// Package testkit is the shared end-to-end test harness. It builds the
// retake-video executable once per test run and runs it as a subprocess with a
// temporary work folder and a temporary per-user config location, so tests
// never touch the real profile, credential store or clipboard. The executable is the only test seam.
package testkit

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/hoangvu12/retake-video/internal/store"
)

var (
	runDir string // temp folder for this test run: the built executable and cached fixtures
	binary string
)

// Main builds the executable, runs the tests and cleans up. Call it from
// TestMain: func TestMain(m *testing.M) { testkit.Main(m) }.
func Main(m *testing.M) {
	code := func() int {
		dir, err := os.MkdirTemp("", "retake-video-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, "testkit:", err)
			return 1
		}
		defer os.RemoveAll(dir)
		runDir = dir
		binary = filepath.Join(dir, "retake-video.exe")
		build := exec.Command("go", "build", "-o", binary, ".")
		build.Dir = moduleRoot()
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "testkit: building retake-video: %v\n%s", err, out)
			return 1
		}
		return m.Run()
	}()
	os.Exit(code)
}

func moduleRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

// Env is one isolated place to run the CLI: its own current folder, config
// folder and work folder.
type Env struct {
	t testing.TB
	// Dir is the current folder commands run in.
	Dir string
	// ConfigDir is passed to the CLI through RETAKE_VIDEO_CONFIG_DIR.
	ConfigDir string
	// Work is the work folder the CLI was pointed at (set by New, empty for Fresh).
	Work string
	// Path, when not nil, replaces PATH for every command (see OnlyPrograms).
	Path *string
	// Vars are extra KEY=value environment entries for every command (see Setenv).
	Vars []string
}

// Setenv sets an environment variable for every later command of this Env,
// e.g. Setenv("RETAKE_VIDEO_POSTS_URL", server.URL).
func (e *Env) Setenv(key, value string) { e.Vars = append(e.Vars, key+"="+value) }

// Fresh returns an Env with an empty config: the CLI sees a first-time user.
func Fresh(t testing.TB) *Env {
	t.Helper()
	if binary == "" {
		t.Fatal("testkit: call testkit.Main from TestMain")
	}
	root := t.TempDir()
	e := &Env{t: t, Dir: filepath.Join(root, "cwd"), ConfigDir: filepath.Join(root, "config")}
	for _, d := range []string{e.Dir, e.ConfigDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// New returns an Env whose work folder is a fresh temp folder, set through
// `retake-video config work`.
func New(t testing.TB) *Env {
	t.Helper()
	e := Fresh(t)
	e.Work = filepath.Join(filepath.Dir(e.Dir), "work")
	e.MustRun("config", "work", e.Work)
	return e
}

// OnlyPrograms makes the CLI see a PATH holding only the named programs
// (looked up on the real PATH, each with the DLLs in its folder), e.g.
// OnlyPrograms("ffmpeg") hides ffprobe.
func (e *Env) OnlyPrograms(names ...string) {
	e.t.Helper()
	dir := filepath.Join(filepath.Dir(e.Dir), "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	for _, n := range names {
		src, err := exec.LookPath(n)
		if err != nil {
			e.t.Fatalf("testkit: %s not on PATH: %v", n, err)
		}
		// The program with the DLLs beside it: a build that loads them from
		// its own folder cannot start without them.
		dlls, _ := filepath.Glob(filepath.Join(filepath.Dir(src), "*.dll"))
		for _, f := range append([]string{src}, dlls...) {
			dst := filepath.Join(dir, filepath.Base(f))
			if _, err := os.Stat(dst); err == nil {
				continue
			}
			if err := os.Link(f, dst); err != nil {
				if err := copyFile(f, dst); err != nil {
					e.t.Fatal(err)
				}
			}
		}
	}
	e.Path = &dir
}

var (
	stubOnce sync.Once
	stubPath string
	stubErr  error
)

// FakeProgram puts a stand-in for program name on this Env's PATH: it prints
// stdout and exits with code, whatever its arguments. Use it after
// OnlyPrograms to add to that PATH; on its own the fakes are all there is.
// It returns a func giving the argument lists it was called with so far.
func (e *Env) FakeProgram(name string, code int, stdout string) func() []string {
	e.t.Helper()
	stubOnce.Do(func() {
		stubPath = filepath.Join(runDir, "stub.exe")
		build := exec.Command("go", "build", "-o", stubPath, "./internal/testkit/stub")
		build.Dir = moduleRoot()
		if out, err := build.CombinedOutput(); err != nil {
			stubErr = fmt.Errorf("building the stub program: %v\n%s", err, out)
		}
	})
	if stubErr != nil {
		e.t.Fatal("testkit:", stubErr)
	}
	dir := filepath.Join(filepath.Dir(e.Dir), "bin")
	if e.Path == nil {
		e.Path = &dir
	}
	dir = *e.Path
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	base := filepath.Join(dir, name)
	if err := copyFile(stubPath, base+".exe"); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(base+".stub", []byte(fmt.Sprintf("%d\n%s", code, stdout)), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return func() []string {
		b, err := os.ReadFile(base + ".args")
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	}
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o755)
}

// Result is what one command gave back.
type Result struct {
	Args   []string
	Code   int
	Stdout string
	Stderr string
}

// Run runs the CLI with args and returns its exit code and output.
func (e *Env) Run(args ...string) Result {
	e.t.Helper()
	return e.RunInput("", args...)
}

// RunInput runs the CLI like Run, with stdin as its standard input.
func (e *Env) RunInput(stdin string, args ...string) Result {
	e.t.Helper()
	cmd := exec.Command(binary, args...)
	cmd.Stdin = strings.NewReader(stdin)
	cmd.Dir = e.Dir
	cmd.Env = e.environ()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	r := Result{Args: args, Stdout: out.String(), Stderr: errb.String()}
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			e.t.Fatalf("testkit: running retake-video %v: %v", args, err)
		}
		r.Code = ee.ExitCode()
	}
	return r
}

// MustRun runs the CLI and fails the test unless it exits 0.
func (e *Env) MustRun(args ...string) Result {
	e.t.Helper()
	r := e.Run(args...)
	if r.Code != 0 {
		e.t.Fatalf("retake-video %s: exit %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), r.Code, r.Stdout, r.Stderr)
	}
	return r
}

// JSON runs the CLI, requires exit 0 and decodes stdout into a fresh T.
func JSON[T any](e *Env, args ...string) T {
	e.t.Helper()
	r := e.MustRun(args...)
	var v T
	r.Decode(e.t, &v)
	return v
}

// Decode parses stdout as JSON into v, failing the test if it isn't JSON.
func (r Result) Decode(t testing.TB, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(r.Stdout), v); err != nil {
		t.Fatalf("retake-video %s: stdout is not JSON (%v):\n%s", strings.Join(r.Args, " "), err, r.Stdout)
	}
}

func (e *Env) environ() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(strings.ToUpper(k), "RETAKE_VIDEO_") {
			continue
		}
		if e.Path != nil && strings.EqualFold(k, "PATH") {
			continue
		}
		env = append(env, kv)
	}
	// Logins go to a file in the temp config folder, never the real
	// credential store, and the real clipboard is never read.
	env = append(env, store.ConfigDirEnv+"="+e.ConfigDir, "RETAKE_VIDEO_CREDS=file", "RETAKE_VIDEO_CLIPBOARD=off")
	if e.Path != nil {
		env = append(env, "PATH="+*e.Path)
	}
	return append(env, e.Vars...)
}
