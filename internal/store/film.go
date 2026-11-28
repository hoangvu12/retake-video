// Film identity and the film folder.
//
// Every film has one folder under the work folder, named by its id. A work
// folder the CLI creates gets a .gitignore of `*`, so films and frames are
// never staged in a repo it sits in:
//
//	<work>/.gitignore
//	<work>/<film id>/
//	  film.json      who the film is: id, kind, title, the video analysed, links
//	  measure.json   cached measurements (probe, per-frame change signals),
//	                 stamped with the source's fingerprint
//	  rgb32x18.bin   cached 32x18 rgb24 frames, n*1728 bytes, valid only
//	                 while measure.json is
//	  luma80x45.bin  cached 80x45 luma frames, n*3600 bytes, for fitting a
//	                 part's scale and shift; valid only while measure.json is
//	  arrivals.json  the frames where text or a mark arrives, measured by the
//	                 sampling pass, with the first frame each one's ink shows
//	                 in and those where more ink goes than comes (leaving),
//	                 stamped with the source's fingerprint
//	  scenes.json    the scenes found from measure.json, kept so commands
//	                 don't find them again; stamped with measure.json's stamp
//	                 and the program's build (a new build finds them afresh)
//	  derived.json   what is worked out from the measurements and takes
//	                 seconds (each scene's camera rows, the end-card
//	                 candidate), each keyed by its inputs; stands while
//	                 scenes.json's stamp does
//	  frames/scene-<n>/<seconds>.jpg
//	                 stills asked for with `frames`, 960 px wide (a time
//	                 a sampled frame already shows is not written again)
//	  look/<seconds>[_crop-<x>-<y>-<w>-<h>][_grid].jpg
//	                 full-resolution stills (or crops) from `look`
//	  look.json      the record of the look images, the crop edges each
//	                 one's content box ran into and whether it holds no
//	                 content at all (empty), so a claim citing a time
//	                 names those still in use (see looks.go), stamped with
//	                 the source's fingerprint; look.json.lock exists while a
//	                 process is adding to it
//	  requested.json the record of those stills, which count as seen frames
//	                 (see requested.go), stamped with the source's
//	                 fingerprint; requested.json.lock exists while a process
//	                 is adding to it (see lock.go)
//	  clips/scene-<n>.mp4, clips/scene-<n>.json
//	                 silent clips from `clip`, each with a stamp of the
//	                 source and range it was cut from
//	  sampled/<seconds>.jpg
//	                 frames sampled by `breakdown` when preparing, 960 px wide
//	  sampled.json   those frames ({seconds, path} relative to the folder),
//	                 the unseen stretches and the changing ones (where
//	                 things arrived on screen at more than one moment
//	                 between frames), stamped with the
//	                 source's fingerprint; sampled and requested frames
//	                 are citable;
//	                 sampled.json.lock exists while a process is sampling
//	                 (see bd/sampled.go and lock.go)
//	  sound.json     cached sound measurement (loudness, every detected hit,
//	                 silences, tempo), stamped with the source's fingerprint;
//	                 scene-change alignment is worked out on each use (see
//	                 analyze/sound.go for the section's fields)
//	  task.md        the task file the agent writes its draft from
//	  draft.json     the agent's draft (breakdown, acts, model)
//	  claims.md      the draft's claims, one per sentence, under headings
//	                 for the parts of the draft with the stills each part
//	                 cites, and the measured scene changes, camera, sound and
//	                 palette, written by `claims` for the blind re-check (the
//	                 CLI never reads it)
//	  claims.json    the claims last sent to the checker (heading, field,
//	                 text, cited times, the stills listed for them and
//	                 each still file's checksum): written only by
//	                 `claims --sent` (the first list too), read by
//	                 `claims` and `validate`; a claim new, reworded, or
//	                 with a still it was checked on lost or re-extracted
//	                 since is a changed one (a still added to its field
//	                 changes only a claim naming its time)
//	  claims-written.json
//	                 {list, handed, claims}: the list last written
//	                 (claims.md or claims-changed.md), how many claims
//	                 it holds, and every claim as it stood then:
//	                 `claims --sent` copies its claims to claims.json
//	                 and reports `handed` as the count sent
//	  claims-changed.md
//	                 only the claims new or changed since claims.json,
//	                 numbered as in claims.md, each heading with every
//	                 still its claims need (act titles' too), from
//	                 `claims --changed`
//	  breakdown.json the checked breakdown: the draft completed with the
//	                 measured parts by `validate` on a pass. It stands only
//	                 while it is newer than draft.json and sampled.json and
//	                 the source is unchanged; `breakdown` removes it otherwise
//	                 and `report` refuses it
//	  report.md      the checked breakdown as Markdown, from `report`; its
//	                 images are paths relative to the folder (sampled/…,
//	                 frames/…), so the folder can be moved
//
// A still's <seconds> (%08.3f) is the time of the film frame it shows, to
// the millisecond.
//
// The colour palette is worked out from rgb32x18.bin's frames on each use
// (see analyze/palette.go) and has no file. Later commands add their own files beside these. Every
// file (stills and clips too) is written through a temporary
// <name>.<random>.tmp[.ext] beside it and a rename (WriteVia). Cached files
// carry a Stamp (stamp.go) and stand only while it matches.
//
// A local file is analysed in place, never copied: its id is its file name
// plus a short hash of its absolute path, so the same file always maps to the
// same folder. A posts.design post's id is its slug; its video is downloaded
// once into the folder beside post.json (see post.go). Cached measurements carry the source's size and modification
// time and are thrown away when either changes.

package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// Film is one film the CLI works on, with its folder.
type Film struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`  // KindLocal or KindPost
	Title     string `json:"title"` // human name
	Video     string `json:"video"` // the file that is analysed
	URL       string `json:"url,omitempty"`
	SourceURL string `json:"sourceUrl,omitempty"`
	Dir       string `json:"-"` // the film folder
	// Downloaded is true when opening the film just downloaded its video.
	Downloaded bool `json:"-"`
}

// KindLocal is a film given as a path to a local video file.
const KindLocal = "local-file"

// OpenFilm resolves a command's film argument (a local video file, or a
// posts.design link or slug) to a Film and creates its folder. Every video
// command resolves its film here, and only here. An existing file always wins
// over a slug of the same name, and a film folder's own video (a post's
// downloaded video.mp4) is that film.
func OpenFilm(arg string) (Film, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return Film{}, err
	}
	work, _, err := WorkFolder(cfg)
	if err != nil {
		return Film{}, err
	}
	if err := makeWork(work); err != nil {
		return Film{}, err
	}
	var f Film
	if _, statErr := os.Stat(arg); statErr != nil {
		client, err := Posts(cfg)
		if err != nil {
			return Film{}, err
		}
		if slug, ok := client.Slug(arg); ok {
			if f, err = postFilm(client, work, slug); err != nil {
				return Film{}, err
			}
		}
	}
	if f.ID == "" {
		f, _ = filmOfVideo(work, arg)
	}
	if f.ID == "" {
		if f, err = localFilm(arg); err != nil {
			return Film{}, err
		}
		f.Dir = filepath.Join(work, f.ID)
		if err := os.MkdirAll(f.Dir, 0o755); err != nil {
			return Film{}, err
		}
	}
	if err := WriteJSON(f.Path("film.json"), f); err != nil {
		return Film{}, err
	}
	return f, nil
}

// makeWork creates the work folder if it isn't there yet, with a .gitignore
// of `*` in it: the work folder often sits in a repo (by default at its
// root), and its films and frames must never be staged there. A folder that
// already exists is left as it is.
func makeWork(work string) error {
	if _, err := os.Stat(work); err == nil {
		return nil
	}
	if err := os.MkdirAll(work, 0o755); err != nil {
		return err
	}
	return WriteFile(filepath.Join(work, ".gitignore"), []byte("# made by retake-video: films and frames never go into git\n*\n"))
}

// filmOfVideo is the film whose folder in the work folder holds arg as the
// video it analyses (a post's downloaded video.mp4): that film, not a new
// local one. ok is false for any other path.
func filmOfVideo(work, arg string) (f Film, ok bool) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return Film{}, false
	}
	dir := filepath.Dir(abs)
	wabs, err := filepath.Abs(work)
	if err != nil || !strings.EqualFold(filepath.Dir(dir), wabs) {
		return Film{}, false
	}
	if err := ReadJSON(filepath.Join(dir, "film.json"), &f); err != nil || f.ID == "" || !strings.EqualFold(filepath.Clean(f.Video), abs) {
		return Film{}, false
	}
	f.Dir = dir
	return f, true
}

func localFilm(arg string) (Film, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return Film{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if strippedPath.MatchString(arg) {
				return Film{}, fmt.Errorf("no such film file: %s: this looks like a Windows path whose backslashes the shell removed "+
					"(Git Bash drops unquoted backslashes): put the path in quotes or write it with forward slashes, e.g. C:/films/launch.mp4", arg)
			}
			return Film{}, fmt.Errorf("no such film file: %s", arg)
		}
		return Film{}, err
	}
	if st.IsDir() {
		return Film{}, fmt.Errorf("%s is a folder, not a video file", arg)
	}
	base := filepath.Base(abs)
	title := strings.TrimSuffix(base, filepath.Ext(base))
	// Windows paths are case-insensitive: hash the lower-cased path.
	sum := sha256.Sum256([]byte(strings.ToLower(abs)))
	return Film{
		ID:    slug(title) + "-" + hex.EncodeToString(sum[:])[:8],
		Kind:  KindLocal,
		Title: title,
		Video: abs,
	}, nil
}

// strippedPath is a drive letter and colon followed by a name, with no
// separator anywhere: a Windows path a shell took the backslashes out of.
var strippedPath = regexp.MustCompile(`^[A-Za-z]:[^\\/]+$`)

// slug keeps letters and digits, joining the rest with single dashes.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if r := []rune(out); len(r) > 40 {
		out = strings.Trim(string(r[:40]), "-")
	}
	if out == "" {
		out = "film"
	}
	return out
}

// Path is a file in the film folder.
func (f Film) Path(name string) string { return filepath.Join(f.Dir, name) }

// Fingerprint identifies the current content of the analysed video by size
// and modification time. Cached measurements are valid only while it holds.
func (f Film) Fingerprint() (string, error) {
	st, err := os.Stat(f.Video)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d:%d", st.Size(), st.ModTime().UnixNano()), nil
}

// WriteJSON writes v as indented JSON, through a temporary file so a reader
// never sees half a file.
func WriteJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(path, append(b, '\n'))
}

// WriteFile writes b to path atomically: through a temporary file of its own
// beside it (so processes writing the same file at once never share one) and
// a rename. On Windows a rename onto a file another process has open fails
// for a moment, so it is retried.
func WriteFile(path string, b []byte) error {
	return WriteVia(path, func(tmp string) error { return os.WriteFile(tmp, b, 0o644) })
}

// WriteVia makes path atomically with write, which writes a temporary file
// beside it (same extension, so tools that go by it still work); the file is
// then renamed into place.
func WriteVia(path string, write func(tmp string) error) error {
	ext := filepath.Ext(path)
	fh, err := os.CreateTemp(filepath.Dir(path), strings.TrimSuffix(filepath.Base(path), ext)+".*.tmp"+ext)
	if err != nil {
		return err
	}
	tmp := fh.Name()
	fh.Close()
	err = write(tmp)
	if err == nil {
		err = retryBusy(func() error { return os.Rename(tmp, path) })
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ReadJSON reads path into v. A missing file returns an error matching
// os.ErrNotExist.
func ReadJSON(path string, v any) error {
	var b []byte
	err := retryBusy(func() (err error) {
		b, err = os.ReadFile(path)
		return err
	})
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	return nil
}
