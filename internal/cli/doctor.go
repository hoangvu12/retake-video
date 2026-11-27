package cli

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/hoangvu12/retake-video/internal/creds"
	"github.com/hoangvu12/retake-video/internal/pd"
	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("doctor", command{
		usage: "",
		help:  "check ffmpeg, ffprobe, the work folder and the posts.design login",
		run:   runDoctor,
	})
}

// ffmpegInstall installs both ffmpeg and ffprobe on Windows.
const ffmpegInstall = "winget install --id Gyan.FFmpeg -e"

type doctorCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Path    string `json:"path,omitempty"`
	Version string `json:"version,omitempty"`
	Install string `json:"install,omitempty"`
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
			c.Note("%s is missing; install it with: %s", p, ch.Install)
		}
		res.Checks = append(res.Checks, ch)
	}
	cfg, err := store.LoadConfig()
	if err != nil {
		return nil, err
	}
	work, src, err := store.WorkFolder(cfg)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(work)
	res.Work = doctorWork{Path: work, Source: src, Exists: statErr == nil}
	res.Login = checkLogin(c, cfg)
	if !res.OK {
		return res, errors.New("some required programs are missing")
	}
	return res, nil
}

// program checks that name is on PATH and reads its version line.
func program(name, install string) doctorCheck {
	path, err := exec.LookPath(name)
	if err != nil {
		return doctorCheck{Name: name, Install: install}
	}
	ch := doctorCheck{Name: name, OK: true, Path: path}
	if out, err := exec.Command(path, "-version").Output(); err == nil {
		// "ffmpeg version 8.1.2-full_build-www.gyan.dev Copyright ..."
		if f := strings.Fields(string(out)); len(f) >= 3 && f[1] == "version" {
			ch.Version = f[2]
		}
	}
	return ch
}

// checkLogin reports the stored login. A missing or expired login is only a
// note: the lists work signed out.
func checkLogin(c *Ctx, cfg store.Config) doctorLogin {
	dir, err := store.ConfigDir()
	if err != nil {
		return doctorLogin{Error: err.Error()}
	}
	cookie, where, ok, err := creds.Open(dir).Load()
	if err != nil {
		return doctorLogin{Error: err.Error()}
	}
	if !ok {
		c.Note("no posts.design login is stored; lists show the first page only (retake-video login --cookie)")
		return doctorLogin{}
	}
	l := doctorLogin{Stored: true, Store: where}
	client, err := store.Posts(cfg)
	if err != nil {
		l.Error = err.Error()
		return l
	}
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
