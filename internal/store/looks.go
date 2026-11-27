// Look stills: every image `look` wrote.
//
//	<work>/<film id>/
//	  look/<seconds>[_crop-…][_grid].jpg   the images
//	  look.json                            the record of them, below
//
// A look image is the frame at its seconds, at full size, cropped or with a
// grid drawn on it. The record lists every one, so a claim citing a time
// can name each image of that frame (see `claims`). It is stamped with the
// source's fingerprint like requested.json.

package store

import (
	"math"
	"os"
	"path/filepath"
	"sort"
)

type lookRecord struct {
	Stamp
	Images []SeenFrame `json:"images"` // in time order, then path
}

const lookFile = "look.json"

// lookVersion changes whenever look images may show another frame than
// their seconds name.
const lookVersion = 1

// Looks returns every look image of the film still on disk, in time order.
func (f Film) Looks() ([]SeenFrame, error) {
	rec, err := f.readLooks()
	if err != nil {
		return nil, err
	}
	out := []SeenFrame{}
	for _, im := range rec.Images {
		if _, err := os.Stat(f.Path(filepath.FromSlash(im.Path))); err == nil {
			out = append(out, im)
		}
	}
	return out, nil
}

// AddLook records a look image (path relative to the film folder). The same
// path again replaces its entry. The record is locked while it is rewritten.
func (f Film) AddLook(im SeenFrame) error {
	unlock, err := Lock(f.Path(lookFile), LockWait)
	if err != nil {
		return err
	}
	defer unlock()
	rec, err := f.readLooks()
	if err != nil {
		return err
	}
	im.Path = filepath.ToSlash(im.Path)
	kept := rec.Images[:0]
	for _, x := range rec.Images {
		if x.Path != im.Path {
			kept = append(kept, x)
		}
	}
	rec.Images = append(kept, im)
	sort.SliceStable(rec.Images, func(i, j int) bool {
		a, b := rec.Images[i], rec.Images[j]
		if math.Abs(a.Seconds-b.Seconds) > sameTime {
			return a.Seconds < b.Seconds
		}
		return a.Path < b.Path
	})
	return WriteJSON(f.Path(lookFile), rec)
}

func (f Film) readLooks() (lookRecord, error) {
	want, err := f.StampFor(lookVersion)
	if err != nil {
		return lookRecord{}, err
	}
	var rec lookRecord
	ok, err := ReadStamped(f.Path(lookFile), want, &rec)
	if err != nil {
		return lookRecord{}, err
	}
	if !ok || rec.Images == nil {
		return lookRecord{Stamp: want, Images: []SeenFrame{}}, nil
	}
	return rec, nil
}
