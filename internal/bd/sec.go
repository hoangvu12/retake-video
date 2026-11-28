package bd

import (
	"encoding/json"

	"github.com/hoangvu12/retake-video/internal/analyze"
)

// Times printed with 3 decimals, as stills are named and cited (see
// analyze.Sec).

type sec = analyze.Sec

func (k EndCandidate) MarshalJSON() ([]byte, error) {
	type plain EndCandidate
	return json.Marshal(struct {
		plain
		From  sec `json:"from"`
		To    sec `json:"to"`
		Still sec `json:"still"`
	}{plain(k), sec(k.From), sec(k.To), sec(k.Still)})
}

func (a Arrival) MarshalJSON() ([]byte, error) {
	type plain Arrival
	return json.Marshal(struct {
		plain
		From sec `json:"from"`
		To   sec `json:"to"`
	}{plain(a), sec(a.From), sec(a.To)})
}

func (c Changing) MarshalJSON() ([]byte, error) {
	type plain Changing
	return json.Marshal(struct {
		plain
		From sec `json:"from"`
		To   sec `json:"to"`
	}{plain(c), sec(c.From), sec(c.To)})
}

func (u Unseen) MarshalJSON() ([]byte, error) {
	type plain Unseen
	return json.Marshal(struct {
		plain
		From sec `json:"from"`
		To   sec `json:"to"`
	}{plain(u), sec(u.From), sec(u.To)})
}
