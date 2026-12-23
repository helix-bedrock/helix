package command_test

import (
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// TestScoresSyntax checks which token a malformed scores value fails at.
func TestScoresSyntax(t *testing.T) {
	for v, want := range map[string]string{
		"{a=x}": "x", "{a}": "}", "5": "5", "{a=1..2..3}": "..", "{=1}": "=", "{a=..}": "}",
		"{a=1,}": "}", "{a=99999999999}": "99999999999", "!{a=1}": "!",
		"{}": "}", "{a=1}": "", "{ a = !1.. , \"b c\"=..-3, d=5..1 }": "",
	} {
		from, to := command.ScoresSyntax(v)
		got := ""
		if from >= 0 {
			got = v[from:to]
		}
		if got != want || from >= 0 && want == "" {
			t.Errorf("%q: failed at %q, want %q", v, got, want)
		}
	}
	out := &command.Output{}
	sc := &command.Scanner{Line: "@a[scores={kills=x}]", Full: "/execute if entity @a[scores={kills=x}]", Base: len("/execute if entity ")}
	if _, _, err := sc.ReadSelector(); err == nil {
		t.Fatal("no error")
	} else {
		err.Report(out)
	}
	if m := out.Messages(); len(m) != 1 || m[0].Text != command.KeySyntax || m[0].Params[0] != "es={kills=" || m[0].Params[1] != "x" || m[0].Params[2] != "}]" {
		t.Errorf("%+v", m)
	}
}

// TestScoresTwice checks scores may be given only once in a selector.
func TestScoresTwice(t *testing.T) {
	sc := &command.Scanner{Line: "@a[scores={a=1},scores={b=2}]", Full: "@a[scores={a=1},scores={b=2}]"}
	_, _, err := sc.ReadSelector()
	if err == nil || err.Key != command.KeyDuplicateArg || len(err.Params) != 1 || err.Params[0] != "scores" {
		t.Errorf("got %+v", err)
	}
}
