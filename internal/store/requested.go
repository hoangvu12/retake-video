// Requested frames: the stills an agent asked for with `frames`.
//
//	<work>/<film id>/
//	  frames/scene-<n>/<seconds>.jpg   requested stills, 960 px wide
//	  requested.json                   the record of them, below
//
// They count as seen frames: a breakdown may cite them, alongside the frames
// sampled at prepare time (which live in their own files). The record is
// stamped with the source's fingerprint; when the source changes, the old
// stills no longer show the film and the record starts empty again.

package store

import (
	"math"
	"os"
	"path/filepath"
	"sort"
)

// SeenFrame is one still that has been shown to the agent.
type SeenFrame struct {
	Seconds float64 `json:"seconds"` // time in the film, 3 decimals
	Path    string  `json:"path"`    // relative to the film folder, with forward slashes
}

type requestedRecord struct {
	Stamp              // the source the stills were made from
	Frames []SeenFrame `json:"frames"` // in time order, one per time
}

const requestedFile = "requested.json"

// requestedVersion changes whenever stills may have shown another frame
// than their seconds name, so such records are dropped. Version 1: every
// still is the exact frame its seconds name.
const requestedVersion = 1

// sameTime is how close two times must be to count as the same frame.
const sameTime = 0.0005

// RequestedFrames returns the film's requested frames, in time order. They
// are empty when none were requested or the source has changed since.
func (f Film) RequestedFrames() ([]SeenFrame, error) {
	rec, err := f.readRequested()
	if err != nil {
		return nil, err
	}
	return rec.Frames, nil
}

// RequestedFrame returns the requested frame at t, if there is one and its
// still is still on disk.
func (f Film) RequestedFrame(t float64) (SeenFrame, bool, error) {
	frames, err := f.RequestedFrames()
	if err != nil {
		return SeenFrame{}, false, err
	}
	for _, fr := range frames {
		if math.Abs(fr.Seconds-t) <= sameTime {
			if _, err := os.Stat(f.Path(filepath.FromSlash(fr.Path))); err != nil {
				return SeenFrame{}, false, nil
			}
			return fr, true, nil
		}
	}
	return SeenFrame{}, false, nil
}

// AddRequestedFrames adds frames to the record. A frame at a time already
// recorded replaces that entry, so asking again never duplicates. The record
// is locked while it is read and rewritten, so processes adding frames at
// once all keep theirs.
func (f Film) AddRequestedFrames(add []SeenFrame) error {
	unlock, err := Lock(f.Path(requestedFile), LockWait)
	if err != nil {
		return err
	}
	defer unlock()
	rec, err := f.readRequested()
	if err != nil {
		return err
	}
	for _, a := range add {
		a.Path = filepath.ToSlash(a.Path)
		i := sort.Search(len(rec.Frames), func(i int) bool { return rec.Frames[i].Seconds >= a.Seconds-sameTime })
		if i < len(rec.Frames) && math.Abs(rec.Frames[i].Seconds-a.Seconds) <= sameTime {
			rec.Frames[i] = a
			continue
		}
		rec.Frames = append(rec.Frames, SeenFrame{})
		copy(rec.Frames[i+1:], rec.Frames[i:])
		rec.Frames[i] = a
	}
	return WriteJSON(f.Path(requestedFile), rec)
}

// readRequested reads the record, empty (stamped with the current source)
// when it is missing or was made from another version of the source.
func (f Film) readRequested() (requestedRecord, error) {
	want, err := f.StampFor(requestedVersion)
	if err != nil {
		return requestedRecord{}, err
	}
	var rec requestedRecord
	ok, err := ReadStamped(f.Path(requestedFile), want, &rec)
	if err != nil {
		return requestedRecord{}, err
	}
	if !ok {
		return requestedRecord{Stamp: want, Frames: []SeenFrame{}}, nil
	}
	if rec.Frames == nil {
		rec.Frames = []SeenFrame{}
	}
	return rec, nil
}
