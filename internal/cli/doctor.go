package cli

import (
	"errors"
	"os"
	"os/exec"
	"strings"

	"github.com/hoangvu12/retake-video/internal/store"
)

func init() {
	register("doctor", command{
		usage: "",
		help:  "check ffmpeg, ffprobe and the work folder",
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
