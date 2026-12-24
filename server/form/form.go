// Package form holds the forms a player can be shown, Bedrock's own windows of buttons and
// fields, and reads the answers clients send back. It knows nothing of players: the player
// package shows a form and hands its answer to the plugin (player.Player.SendForm).
//
// An answer is checked against the form it answers before anyone reads it: a client may send
// anything, so one that does not fit (a button the form does not have, a value of the wrong
// kind or out of range) counts as the form closed. That check is Helix's own rule.
//
// API: stable
package form

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Form is a window a player is shown: an ActionForm, a ModalForm or a CustomForm.
type Form interface {
	// MarshalJSON is the form as clients read it.
	MarshalJSON() ([]byte, error)
	// Read reads the answer a client sent for the form, false if it does not fit the form.
	Read(data []byte) (Response, bool)
}

// Response is a player's answer to a form.
type Response struct {
	// Closed says the player closed the form without answering, Busy that its client could not
	// show it (another screen was open, so it was closed too). Neither has the rest.
	Closed, Busy bool
	// Button is the button pressed: an ActionForm's by index, a ModalForm's 0 for Yes and 1 for
	// No.
	Button int
	// values are a CustomForm's answers, one for each element.
	values []any
}

// Text is the answer to the CustomForm Input at index i, "" for another element.
func (r Response) Text(i int) string {
	s, _ := r.value(i).(string)
	return s
}

// Bool is the answer to the CustomForm Toggle at index i, false for another element.
func (r Response) Bool(i int) bool {
	b, _ := r.value(i).(bool)
	return b
}

// Number is the answer to the CustomForm Slider at index i, 0 for another element.
func (r Response) Number(i int) float64 {
	f, _ := r.value(i).(float64)
	return f
}

// Choice is the option picked in the CustomForm Dropdown or StepSlider at index i, by index;
// 0 for another element.
func (r Response) Choice(i int) int {
	n, _ := r.value(i).(int)
	return n
}

// value is the answer at index i, nil when there is none.
func (r Response) value(i int) any {
	if i < 0 || i >= len(r.values) {
		return nil
	}
	return r.values[i]
}

// closed is the Response of a form closed without an answer, the null clients send for it.
var closed = Response{Closed: true}

// jsonNull is JSON's word for no value.
const jsonNull = "null"

// The types of a form, as clients know them.
const (
	// typeAction is an ActionForm.
	typeAction = "form"
	// typeModal is a ModalForm.
	typeModal = "modal"
)

// Where the picture on a button comes from.
const (
	// imagePath is a texture in a resource pack.
	imagePath = "path"
	// imageURL is a web address.
	imageURL = "url"
)

// isNull reports whether data is JSON's null, which a client sends for a form closed.
func isNull(data []byte) bool { return string(bytes.TrimSpace(data)) == jsonNull }

// ActionForm is a list of buttons, under a title and a body text.
type ActionForm struct {
	Title, Body string
	Buttons     []Button
}

// Button is a button of an ActionForm.
type Button struct {
	Text string
	// Image is the picture on the button, empty for none: a texture in a resource pack
	// ("textures/items/apple") or a web address ("https://...").
	Image string
}

// MarshalJSON is the form as clients read it.
func (f ActionForm) MarshalJSON() ([]byte, error) {
	type image struct {
		Type string `json:"type"`
		Data string `json:"data"`
	}
	type button struct {
		Text  string `json:"text"`
		Image *image `json:"image,omitempty"`
	}
	buttons := make([]button, 0, len(f.Buttons))
	for _, b := range f.Buttons {
		out := button{Text: b.Text}
		if b.Image != "" {
			kind := imagePath
			if strings.HasPrefix(b.Image, "http://") || strings.HasPrefix(b.Image, "https://") {
				kind = imageURL
			}
			out.Image = &image{Type: kind, Data: b.Image}
		}
		buttons = append(buttons, out)
	}
	return json.Marshal(struct {
		Type    string   `json:"type"`
		Title   string   `json:"title"`
		Content string   `json:"content"`
		Buttons []button `json:"buttons"`
	}{typeAction, f.Title, f.Body, buttons})
}

// Read reads the button pressed.
func (f ActionForm) Read(data []byte) (Response, bool) {
	if isNull(data) {
		return closed, true
	}
	var n int
	if err := json.Unmarshal(data, &n); err != nil || n < 0 || n >= len(f.Buttons) {
		return Response{}, false
	}
	return Response{Button: n}, true
}

// ModalForm is a question with two buttons, Yes above No, under a title.
type ModalForm struct {
	Title, Body string
	Yes, No     string
}

// MarshalJSON is the form as clients read it.
func (f ModalForm) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Type    string `json:"type"`
		Title   string `json:"title"`
		Content string `json:"content"`
		Button1 string `json:"button1"`
		Button2 string `json:"button2"`
	}{typeModal, f.Title, f.Body, f.Yes, f.No})
}

// Read reads the button pressed: true for Yes, false for No.
func (f ModalForm) Read(data []byte) (Response, bool) {
	if isNull(data) {
		return closed, true
	}
	var yes bool
	if err := json.Unmarshal(data, &yes); err != nil {
		return Response{}, false
	}
	if yes {
		return Response{Button: 0}, true
	}
	return Response{Button: 1}, true
}
