package cli

import (
	"encoding/json"

	"github.com/hoangvu12/retake-video/internal/analyze"
)

// Times printed with 3 decimals, as stills are named and cited (see
// analyze.Sec).

type sec = analyze.Sec

func (s still) MarshalJSON() ([]byte, error) {
	type plain still
	return json.Marshal(struct {
		plain
		Time sec `json:"time"`
	}{plain(s), sec(s.Time)})
}

func (s sceneItem) MarshalJSON() ([]byte, error) {
	type plain sceneItem
	return json.Marshal(struct {
		plain
		Start   sec `json:"start"`
		End     sec `json:"end"`
		Seconds sec `json:"seconds"`
	}{plain(s), sec(s.Start), sec(s.End), sec(s.Seconds)})
}

// A cut has no mid-change still: its still is null.
func (t transition) MarshalJSON() ([]byte, error) {
	type plain transition
	var still *sec
	if t.Kind != analyze.KindCut && t.Still > 0 {
		s := sec(t.Still)
		still = &s
	}
	return json.Marshal(struct {
		plain
		From  sec  `json:"from"`
		To    sec  `json:"to"`
		Still *sec `json:"still"`
	}{plain(t), sec(t.From), sec(t.To), still})
}

func (s compactScene) MarshalJSON() ([]byte, error) {
	type plain compactScene
	return json.Marshal(struct {
		plain
		Start sec `json:"start"`
		End   sec `json:"end"`
	}{plain(s), sec(s.Start), sec(s.End)})
}

func (r clipResult) MarshalJSON() ([]byte, error) {
	type plain clipResult
	return json.Marshal(struct {
		plain
		Start   sec `json:"start"`
		End     sec `json:"end"`
		Seconds sec `json:"seconds"`
	}{plain(r), sec(r.Start), sec(r.End), sec(r.Seconds)})
}

func (r lookResult) MarshalJSON() ([]byte, error) {
	type plain lookResult
	return json.Marshal(struct {
		plain
		Seconds sec `json:"seconds"`
	}{plain(r), sec(r.Seconds)})
}
