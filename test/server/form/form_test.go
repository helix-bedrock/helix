package form_test

import (
	"encoding/json"
	"testing"

	"github.com/helix-bedrock/helix/server/form"
)

// marshal is f as clients read it.
func marshal(t *testing.T, f form.Form) string {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Forms are sent in the JSON clients read: buttons with a texture or a web picture, the two
// modal buttons, and each field with its settings; lists never null.
func TestFormJSON(t *testing.T) {
	cases := []struct {
		f    form.Form
		want string
	}{
		{form.ActionForm{Title: "Warps", Body: "Pick one", Buttons: []form.Button{{Text: "Spawn", Image: "textures/items/compass_item"}, {Text: "Shop", Image: "https://example.com/shop.png"}, {Text: "Arena"}}},
			`{"type":"form","title":"Warps","content":"Pick one","buttons":[{"text":"Spawn","image":{"type":"path","data":"textures/items/compass_item"}},{"text":"Shop","image":{"type":"url","data":"https://example.com/shop.png"}},{"text":"Arena"}]}`},
		{form.ActionForm{Title: "Empty"}, `{"type":"form","title":"Empty","content":"","buttons":[]}`},
		{form.ModalForm{Title: "Sure?", Body: "Reset your plot", Yes: "Reset", No: "Keep"},
			`{"type":"modal","title":"Sure?","content":"Reset your plot","button1":"Reset","button2":"Keep"}`},
		{form.CustomForm{Title: "Settings", Elements: []form.Element{
			form.Label{Text: "Your options"},
			form.Input{Text: "Nickname", Placeholder: "name", Default: "Steve"},
			form.Toggle{Text: "PvP", Default: true},
			form.Slider{Text: "Volume", Min: 0, Max: 10, Step: 0.5, Default: 5},
			form.StepSlider{Text: "Size", Steps: []string{"S", "M", "L"}, Default: 1},
			form.Dropdown{Text: "Team", Options: []string{"Red", "Blue"}},
			form.Dropdown{Text: "None"},
		}}, `{"type":"custom_form","title":"Settings","content":[{"type":"label","text":"Your options"},` +
			`{"type":"input","text":"Nickname","placeholder":"name","default":"Steve"},{"type":"toggle","text":"PvP","default":true},` +
			`{"type":"slider","text":"Volume","min":0,"max":10,"step":0.5,"default":5},{"type":"step_slider","text":"Size","steps":["S","M","L"],"default":1},` +
			`{"type":"dropdown","text":"Team","options":["Red","Blue"],"default":0},{"type":"dropdown","text":"None","options":[],"default":0}]}`},
		{form.CustomForm{}, `{"type":"custom_form","title":"","content":[]}`},
	}
	for _, c := range cases {
		if got := marshal(t, c.f); got != c.want {
			t.Errorf("got  %s\nwant %s", got, c.want)
		}
	}
}

// Answers are read when they fit the form; null is the form closed, and anything that does not
// fit is refused.
func TestFormRead(t *testing.T) {
	action := form.ActionForm{Buttons: []form.Button{{Text: "a"}, {Text: "b"}}}
	modal := form.ModalForm{Yes: "y", No: "n"}
	custom := form.CustomForm{Elements: []form.Element{
		form.Label{}, form.Input{}, form.Toggle{}, form.Slider{Min: 1, Max: 3, Step: 0.1}, form.StepSlider{Steps: []string{"x", "y"}}, form.Dropdown{Options: []string{"p", "q", "r"}},
	}}
	cases := []struct {
		name string
		f    form.Form
		data string
		ok   bool
		want func(r form.Response) bool
	}{
		{"button", action, "1", true, func(r form.Response) bool { return !r.Closed && r.Button == 1 }},
		{"first button", action, " 0\n", true, func(r form.Response) bool { return !r.Closed && r.Button == 0 }},
		{"closed", action, "null", true, func(r form.Response) bool { return r.Closed }},
		{"button past the end", action, "2", false, nil},
		{"negative button", action, "-1", false, nil},
		{"fraction of a button", action, "0.5", false, nil},
		{"button as text", action, `"1"`, false, nil},
		{"yes", modal, "true", true, func(r form.Response) bool { return !r.Closed && r.Button == 0 }},
		{"no", modal, "false", true, func(r form.Response) bool { return !r.Closed && r.Button == 1 }},
		{"modal closed", modal, "null", true, func(r form.Response) bool { return r.Closed }},
		{"modal number", modal, "1", false, nil},
		{"fields", custom, `[null,"hello",true,2.5,1,2]`, true, func(r form.Response) bool {
			return !r.Closed && r.Text(1) == "hello" && r.Bool(2) && r.Number(3) == 2.5 && r.Choice(4) == 1 && r.Choice(5) == 2 &&
				r.Text(2) == "" && r.Bool(1) == false && r.Choice(9) == 0 && r.Number(-1) == 0
		}},
		{"slider ends", custom, `[null,"",false,3,0,0]`, true, func(r form.Response) bool { return r.Number(3) == 3 }},
		{"custom closed", custom, "null", true, func(r form.Response) bool { return r.Closed }},
		{"too few", custom, `[null,"",false,2,1]`, false, nil},
		{"too many", custom, `[null,"",false,2,1,0,null]`, false, nil},
		{"label with a value", custom, `["x","",false,2,1,0]`, false, nil},
		{"input not text", custom, `[null,5,false,2,1,0]`, false, nil},
		{"input null", custom, `[null,null,false,2,1,0]`, false, nil},
		{"toggle not a bool", custom, `[null,"",1,2,1,0]`, false, nil},
		{"slider below", custom, `[null,"",false,0.5,1,0]`, false, nil},
		{"slider above", custom, `[null,"",false,3.5,1,0]`, false, nil},
		{"step past the end", custom, `[null,"",false,2,2,0]`, false, nil},
		{"option past the end", custom, `[null,"",false,2,1,3]`, false, nil},
		{"option fraction", custom, `[null,"",false,2,1,0.5]`, false, nil},
		{"not a list", custom, `{"a":1}`, false, nil},
		{"broken", custom, `[null,`, false, nil},
	}
	for _, c := range cases {
		r, ok := c.f.Read([]byte(c.data))
		if ok != c.ok {
			t.Errorf("%s: read %v, want %v", c.name, ok, c.ok)
			continue
		}
		if ok && !c.want(r) {
			t.Errorf("%s: read %+v", c.name, r)
		}
	}
}
