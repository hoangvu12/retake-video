package analyze

import (
	"encoding/json"
	"fmt"
	"hash/fnv"

	"github.com/hoangvu12/retake-video/internal/store"
)

// derivedFile keeps what is worked out from the measurements and takes
// seconds on a long film (each scene's camera rows, the end-card candidate),
// so the many commands of a breakdown don't work it out again each time.
// It stands while scenes.json's stamp does (the same measurements, by the
// same build); each entry is keyed by its inputs.
const derivedFile = "derived.json"

type derivedRec struct {
	store.Stamp
	Entries map[string]json.RawMessage `json:"entries"`
}

// memo fills v with the entry kind for the inputs key, from derived.json or
// by compute (which fills v), keeping it there.
func (m *Measure) memo(kind string, key any, v any, compute func()) {
	stamp, keep := m.scenesStamp()
	if !keep {
		compute()
		return
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%s|%v|%v", kind, key, m.arrived)
	id := fmt.Sprintf("%s-%x", kind, h.Sum64())
	if m.derived == nil {
		var rec derivedRec
		if ok, _ := store.ReadStamped(m.film.Path(derivedFile), stamp, &rec); ok && rec.Entries != nil {
			m.derived = rec.Entries
		} else {
			m.derived = map[string]json.RawMessage{}
		}
	}
	if raw, ok := m.derived[id]; ok && json.Unmarshal(raw, v) == nil {
		return
	}
	compute()
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	// Entries another process kept since are kept too.
	var rec derivedRec
	if ok, _ := store.ReadStamped(m.film.Path(derivedFile), stamp, &rec); ok && rec.Entries != nil {
		for k, e := range rec.Entries {
			if _, have := m.derived[k]; !have {
				m.derived[k] = e
			}
		}
	}
	m.derived[id] = raw
	store.WriteJSON(m.film.Path(derivedFile), derivedRec{Stamp: stamp, Entries: m.derived}) // a cache: a failed write only costs time
}

// scenesKey identifies a list of scenes for memo.
func scenesKey(scenes []Scene) []sceneRec {
	out := make([]sceneRec, len(scenes))
	for i, s := range scenes {
		out[i] = recOf(s)
	}
	return out
}
