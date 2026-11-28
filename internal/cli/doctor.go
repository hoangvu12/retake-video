package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/hoangvu12/retake-video/internal/ff"
	"github.com/hoangvu12/retake-video/internal/pd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("doctor", command{
		usage: "",
		help:  "check ffmpeg, ffprobe, the work folder, the posts.design login, and Node 22 and HyperFrames (for remake and rebuild)",
		run:   runDoctor,
	})
}

// ffmpegInstall installs both ffmpeg and ffprobe on Windows.
const ffmpegInstall = "winget install --id Gyan.FFmpeg -e"

// nodeInstall installs the current Node.js LTS (22 or later) on Windows.
const nodeInstall = "winget install --id OpenJS.NodeJS.LTS -e"

// hyperframesInstall fetches the HyperFrames package into npx's cache. It
// does not download Chrome; the first render does.
const hyperframesInstall = "npx --yes hyperframes --version"

// hyperframesTimeout bounds the cached-HyperFrames check.
const hyperframesTimeout = 60 * time.Second

// renderSkills are the skills that render with HyperFrames; only they need
// Node and HyperFrames, so those checks never fail doctor.
var renderSkills = []string{"remake", "rebuild"}

type doctorCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Install string `json:"install,omitempty"`
	// NeededFor names the skills that need an optional program; empty for
	// programs every command needs.
	NeededFor []string `json:"neededFor,omitempty"`
	// Problem says why an optional program isn't ready.
	Problem string `json:"problem,omitempty"`
}

type doctorWork struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	Exists bool   `json:"exists"`
}

type doctorResult struct {
	OK     bool          `json:"ok"`
	Checks []doctorCheck `json:"checks"`
	Work   doctorWork    `json:"work"`
	Login  doctorLogin   `json:"login"`
}

// doctorLogin is the posts.design login: whether one is stored, and whether
// it still opens page 2 of a search (null when none is stored or the check
// could not run).
type doctorLogin struct {
	Stored bool   `json:"stored"`
	Valid  *bool  `json:"valid"`
	Store  string `json:"store,omitempty"`
	Error  string `json:"error,omitempty"`
}

func runDoctor(c *Ctx, args []string) (any, error) {
	if len(args) > 0 {
		return nil, usagef("doctor takes no arguments")
	}
	res := doctorResult{OK: true}
	for _, p := range []string{"ffmpeg", "ffprobe"} {
		ch := program(p, ffmpegInstall)
		if !ch.OK {
			res.OK = false
			c.Note("%s; install it with: %s", ch.Problem, ch.Install)
		}
		res.Checks = append(res.Checks, ch)
	}
	node := checkNode()
	res.Checks = append(res.Checks, node, checkHyperFrames(node))
	for _, ch := range res.Checks[len(res.Checks)-2:] {
		if !ch.OK {
			msg := fmt.Sprintf("%s is not ready for %s: %s", ch.Name, strings.Join(ch.NeededFor, " and "), ch.Problem)
			if ch.Install != "" {
				msg += "; " + ch.Install
			}
			c.Note("%s", msg)
		}
	}
	s, err := openSite()
	if err != nil {
		return nil, err
	}
	work, src, err := store.WorkFolder(s.cfg)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(work)
	res.Work = doctorWork{Path: work, Source: src, Exists: statErr == nil}
	res.Login = checkLogin(c, s)
	if !res.OK {
		return res, errors.New("some required programs are missing or cannot run")
	}
	return res, nil
}

// program checks that name is on PATH and runs `name -version`: a program
// that cannot start or fails there fails the check, with its error.
func program(name, install string) doctorCheck {
	path, err := exec.LookPath(name)
	if err != nil {
		return doctorCheck{Name: name, Install: install, Problem: name + " is not on PATH"}
	}
	ch := doctorCheck{Name: name, Path: path, Install: install}
	cmd := exec.Command(path, "-version")
	var errb strings.Builder
	cmd.Stderr = &errb
	out, err := cmd.Output()
	switch {
	case err != nil && ff.NotStarted(err, errb.String()):
		ch.Problem = ff.CouldNotStart(name, err).Error()
		return ch
	case err != nil:
		ch.Problem = fmt.Sprintf("%s -version failed: %v: %s", name, err, strings.TrimSpace(errb.String()))
		return ch
	}
	// "ffmpeg version 8.1.2-full_build-www.gyan.dev Copyright ..."
	if f := strings.Fields(string(out)); len(f) >= 3 && f[1] == "version" {
		ch.Version = f[2]
	}
	ch.OK, ch.Install = true, ""
	return ch
}

// checkNode looks for Node.js on PATH.
func checkNode() doctorCheck {
	ch := doctorCheck{Name: "node", NeededFor: renderSkills}
	path, err := exec.LookPath("node")
	if err != nil {
		ch.Problem = "node is not on PATH"
		ch.Install = nodeInstall
		return ch
	}
	ch.Path = path
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		ch.Problem = "node --version failed: " + err.Error()
		ch.Install = nodeInstall
		return ch
	}
	// "v22.3.0"
	ch.Version = strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	major, _, _ := strings.Cut(ch.Version, ".")
	if n, err := strconv.Atoi(major); err != nil || n < 22 {
		ch.Problem = fmt.Sprintf("node %s is older than 22", ch.Version)
		ch.Install = nodeInstall
		return ch
	}
	ch.OK = true
	return ch
}

// checkHyperFrames reports whether HyperFrames can run.
func checkHyperFrames(node doctorCheck) doctorCheck {
	ch := doctorCheck{Name: "hyperframes", NeededFor: renderSkills}
	if !node.OK {
		ch.Problem = "HyperFrames runs on Node.js 22 or later"
		return ch
	}
	npx, err := exec.LookPath("npx")
	if err != nil {
		ch.Problem = "npx is not on PATH (it comes with Node.js)"
		ch.Install = nodeInstall
		return ch
	}
	// --no-install: look only at what npx has cached, never download the
	// package (and the version command never fetches Chrome).
	ctx, cancel := context.WithTimeout(context.Background(), hyperframesTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, npx, "--no-install", "hyperframes", "--version")
	cmd.Env = append(os.Environ(), "HYPERFRAMES_NO_TELEMETRY=1", "DO_NOT_TRACK=1")
	out, err := cmd.Output()
	if err != nil {
		ch.Problem = "HyperFrames is not downloaded yet (npx fetches it on first use)"
		ch.Install = hyperframesInstall
		return ch
	}
	lines := strings.Fields(string(out))
	if len(lines) > 0 {
		ch.Version = lines[len(lines)-1]
	}
	ch.OK = true
	return ch
}

// checkLogin reports the stored login. A missing or expired login is only a
// note: the lists work signed out.
func checkLogin(c *Ctx, s site) doctorLogin {
	cookie, where, ok, err := s.login.Load()
	if err != nil {
		return doctorLogin{Error: err.Error()}
	}
	if !ok {
		c.Note("no posts.design login is stored; lists show the first page only (retake-video login --cookie)")
		return doctorLogin{}
	}
	l := doctorLogin{Stored: true, Store: where}
	client := s.client
	client.SetCookie(cookie)
	valid := false
	switch err := client.CheckLogin(); {
	case err == nil:
		valid = true
	case errors.Is(err, pd.ErrLoginRefused):
		c.Note("the stored posts.design login no longer works (it may have expired); run retake-video login --cookie again")
	default:
		l.Error = "checking the login: " + err.Error()
		c.Note("%s", l.Error)
		return l
	}
	l.Valid = &valid
	return l
}
