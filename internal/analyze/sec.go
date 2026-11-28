package analyze

import (
	"encoding/json"
	"strconv"
)

// Sec is a time in the film, in seconds, printed in JSON with 3 decimals the
// way stills are named and cited (2.240, never 2.24). It reads any number.
type Sec float64

func (s Sec) MarshalJSON() ([]byte, error) {
	return []byte(strconv.FormatFloat(float64(s), 'f', 3, 64)), nil
}

// MarshalJSON prints the move's times with 3 decimals (see Sec).
func (c CameraMove) MarshalJSON() ([]byte, error) {
	type plain CameraMove
	return json.Marshal(struct {
		plain
		From Sec `json:"from"`
		To   Sec `json:"to"`
	}{plain(c), Sec(c.From), Sec(c.To)})
}

// MarshalJSON prints the card's times with 3 decimals (see Sec).
func (c TitleCard) MarshalJSON() ([]byte, error) {
	type plain TitleCard
	return json.Marshal(struct {
		plain
		Start Sec `json:"start"`
		End   Sec `json:"end"`
	}{plain(c), Sec(c.Start), Sec(c.End)})
}

// MarshalJSON prints the hit's time with 3 decimals (see Sec).
func (h Hit) MarshalJSON() ([]byte, error) {
	type plain Hit
	return json.Marshal(struct {
		plain
		Seconds Sec `json:"seconds"`
	}{plain(h), Sec(h.Seconds)})
}

// MarshalJSON prints the silence's times with 3 decimals (see Sec).
func (s Silence) MarshalJSON() ([]byte, error) {
	type plain Silence
	return json.Marshal(struct {
		plain
		From Sec `json:"from"`
		To   Sec `json:"to"`
	}{plain(s), Sec(s.From), Sec(s.To)})
}

// MarshalJSON prints the scale-in's times with 3 decimals (see Sec).
func (s ScaleIn) MarshalJSON() ([]byte, error) {
	type plain ScaleIn
	return json.Marshal(struct {
		plain
		From Sec `json:"from"`
		To   Sec `json:"to"`
	}{plain(s), Sec(s.From), Sec(s.To)})
}
