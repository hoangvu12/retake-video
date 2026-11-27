package store

import (
	"errors"
	"os"
)

// Stamp says what a file made from a film was made from: the source's
// fingerprint, and the version of the code that made it (0 for files whose
// meaning never changes). A file stands only while its stamp is the one
// StampFor gives now. Embed it in a file's record; its fields sit at the
// record's top level.
type Stamp struct {
	Version int    `json:"version,omitempty"`
	Source  string `json:"source"` // the film's fingerprint when the file was made
}

// Stamped is a record that carries a Stamp (any struct embedding one).
type Stamped interface{ stamp() Stamp }

func (s Stamp) stamp() Stamp { return s }

// StampFor is the stamp a file made from the film now, by code at version,
// carries.
func (f Film) StampFor(version int) (Stamp, error) {
	fp, err := f.Fingerprint()
	return Stamp{Version: version, Source: fp}, err
}

// ReadStamped reads the JSON file at path into v and says whether it still
// stands: present and stamped want. err is for a file that is there but
// can't be read; a missing file is just not ok.
func ReadStamped(path string, want Stamp, v Stamped) (ok bool, err error) {
	err = ReadJSON(path, v)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return v.stamp() == want, nil
}
