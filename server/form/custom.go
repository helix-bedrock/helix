package form

import (
	"encoding/json"
	"math"
)

// CustomForm is a form of fields the player fills in, under a title: labels, text inputs,
// toggles, sliders, step sliders and dropdowns. Its answer has one value for each element, read
// by the element's index (Response.Text, Bool, Number, Choice).
type CustomForm struct {
	Title    string
	Elements []Element
}

// Element is a field of a CustomForm: a Label, Input, Toggle, Slider, StepSlider or Dropdown.
type Element interface {
	// shape is the element as clients read it.
	shape() any
	// read checks the element's answer and reads it.
	read(raw json.RawMessage) (any, bool)
}

// MarshalJSON is the form as clients read it.
func (f CustomForm) MarshalJSON() ([]byte, error) {
	content := make([]any, 0, len(f.Elements))
	for _, e := range f.Elements {
		content = append(content, e.shape())
	}
	return json.Marshal(struct {
		Type    string `json:"type"`
		Title   string `json:"title"`
		Content []any  `json:"content"`
	}{"custom_form", f.Title, content})
}

// Read reads the answers, one for each element: a client sends null for a label.
func (f CustomForm) Read(data []byte) (Response, bool) {
	if isNull(data) {
		return closed, true
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || len(raw) != len(f.Elements) {
		return Response{}, false
	}
	values := make([]any, len(raw))
	for i, e := range f.Elements {
		v, ok := e.read(raw[i])
		if !ok {
			return Response{}, false
		}
		values[i] = v
	}
	return Response{values: values}, true
}

// Label is a line of text.
type Label struct{ Text string }

func (e Label) shape() any {
	return struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{"label", e.Text}
}

// read reports that the answer is empty, as a label has none.
//
//nolint:unparam // as every Element reads its answer, and a label has none
func (Label) read(raw json.RawMessage) (any, bool) { return nil, isNull(raw) }

// Input is a box the player types text in.
type Input struct {
	Text string
	// Placeholder is shown in the box while it is empty, Default is the text it starts with.
	Placeholder, Default string
}

func (e Input) shape() any {
	return struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Placeholder string `json:"placeholder"`
		Default     string `json:"default"`
	}{"input", e.Text, e.Placeholder, e.Default}
}

func (Input) read(raw json.RawMessage) (any, bool) {
	var s string
	err := json.Unmarshal(raw, &s)
	return s, err == nil && !isNull(raw)
}

// Toggle is a switch, on or off.
type Toggle struct {
	Text    string
	Default bool
}

func (e Toggle) shape() any {
	return struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Default bool   `json:"default"`
	}{"toggle", e.Text, e.Default}
}

func (Toggle) read(raw json.RawMessage) (any, bool) {
	var b bool
	err := json.Unmarshal(raw, &b)
	return b, err == nil && !isNull(raw)
}

// Slider picks a number from Min to Max in steps of Step, starting at Default.
type Slider struct {
	Text                    string
	Min, Max, Step, Default float64
}

func (e Slider) shape() any {
	return struct {
		Type    string  `json:"type"`
		Text    string  `json:"text"`
		Min     float64 `json:"min"`
		Max     float64 `json:"max"`
		Step    float64 `json:"step"`
		Default float64 `json:"default"`
	}{"slider", e.Text, e.Min, e.Max, e.Step, e.Default}
}

// sliderSlack allows for a slider's steps added up in floating point.
const sliderSlack = 1e-6

func (e Slider) read(raw json.RawMessage) (any, bool) {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || isNull(raw) || f < e.Min-sliderSlack || f > e.Max+sliderSlack {
		return nil, false
	}
	return f, true
}

// StepSlider picks one of Steps with a slider, starting at the one at index Default.
type StepSlider struct {
	Text    string
	Steps   []string
	Default int
}

func (e StepSlider) shape() any {
	return struct {
		Type    string   `json:"type"`
		Text    string   `json:"text"`
		Steps   []string `json:"steps"`
		Default int      `json:"default"`
	}{"step_slider", e.Text, nonNil(e.Steps), e.Default}
}

func (e StepSlider) read(raw json.RawMessage) (any, bool) { return readChoice(raw, len(e.Steps)) }

// Dropdown picks one of Options from a list, starting at the one at index Default.
type Dropdown struct {
	Text    string
	Options []string
	Default int
}

func (e Dropdown) shape() any {
	return struct {
		Type    string   `json:"type"`
		Text    string   `json:"text"`
		Options []string `json:"options"`
		Default int      `json:"default"`
	}{"dropdown", e.Text, nonNil(e.Options), e.Default}
}

func (e Dropdown) read(raw json.RawMessage) (any, bool) { return readChoice(raw, len(e.Options)) }

// readChoice reads the index of one of n options.
func readChoice(raw json.RawMessage, n int) (any, bool) {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil || isNull(raw) || f != math.Trunc(f) || f < 0 || f >= float64(n) {
		return nil, false
	}
	return int(f), true
}

// nonNil is s, empty rather than nil so it is sent as [].
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
