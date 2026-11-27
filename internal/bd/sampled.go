package bd

import (
	"os"
	"path/filepath"

	"github.com/hoangvu12/retake-video/internal/store"
)

// SampledVersion changes whenever sampling changes, so old samples are
// redone.
const SampledVersion = 2

// Sampled is <film>/sampled.json: the frames picked at prepare time and the
// stretches they leave unseen. Paths are relative to the film folder, with
// forward slashes, as in requested.json.
type Sampled struct {
	store.Stamp
	Frames []store.SeenFrame `json:"frames"`
	Unseen []Unseen          `json:"unseen"`
}

// ReadSampled reads the film's sampled.json; ok is false when it is missing,
// was sampled from another version of the source or by other sampling, or
// lists no frames.
func ReadSampled(film store.Film) (rec Sampled, ok bool, err error) {
	want, err := film.StampFor(SampledVersion)
	if err != nil {
		return Sampled{}, false, err
	}
	ok, err = store.ReadStamped(film.Path(SampledFile), want, &rec)
	return rec, ok && len(rec.Frames) > 0, err
}

// StillsThere reports whether every sampled frame's still is on disk.
func (s Sampled) StillsThere(film store.Film) bool {
	for _, fr := range s.Frames {
		if _, err := os.Stat(film.Path(filepath.FromSlash(fr.Path))); err != nil {
			return false
		}
	}
	return true
}
