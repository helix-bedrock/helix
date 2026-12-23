package command_test

import (
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// A JSON argument's mistakes are shown where they are, as BDS shows them.
func TestJSONArgument(t *testing.T) {
	for in, want := range map[string]string{
		``:                                 "",
		`"hello"`:                          `"hello"`,
		`hello:world`:                      `hello:world`,
		`5.5`:                              `5.5`,
		`null`:                             `null`,
		`[1,2]`:                            `1`,
		`{"rawtext":[1 2]}`:                `2`,
		`{5.5:"a"}`:                        `5.5`,
		`{[1]:"a"}`:                        `[`,
		`{"a":1`:                           ``,
		`{"a":1} x`:                        `x`,
		`{"a":1,}`:                         `}`,
		`{"a":'b'}`:                        `'b'}`,
		`{} {}`:                            `{`,
		`{"a":"b}`:                         `"b}`,
		`{"rawtext":[{"text":"a\"b"}]}`:    "ok",
		`{"b":[{"a":-1.5e3,"b":true},{}]}`: "ok",
		`[{"a":1}]`:                        `{`,
		`{"b":null}`:                       `null`,
		`{"a":5..7}`:                       `..`,
		`{5..7:"a"}`:                       `5`,
		`{!5:"a"}`:                         `!`,
		`{..7:"a"}`:                        "ok",
		`{-5:"a"}`:                         "ok",
		`{5a:"a"}`:                         "ok",
		`{a:1}`:                            "ok",
	} {
		sc := &command.Scanner{Line: in, Full: in}
		got := "ok"
		if v, err := sc.ReadJSON(); err != nil {
			got = in[err.Start:err.End]
		} else if string(v) != in {
			t.Errorf("%s: read as %s", in, v)
		}
		if got != want {
			t.Errorf("%s: wrong at %q, want %q", in, got, want)
		}
	}
	deep := make([]byte, 1<<20)
	for i := range deep {
		deep[i] = '['
	}
	if _, err := (&command.Scanner{Line: `{"a":` + string(deep)}).ReadJSON(); err == nil {
		t.Error("endless nesting was accepted")
	}
}
