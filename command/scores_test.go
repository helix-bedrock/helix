package command

import "testing"

// TestScoresSyntax checks which token a malformed scores value fails at.
func TestScoresSyntax(t *testing.T) {
	for v, want := range map[string]string{
		"{a=x}": "x", "{a}": "}", "5": "5", "{a=1..2..3}": "..", "{=1}": "=", "{a=..}": "}",
		"{a=1,}": "}", "{a=99999999999}": "99999999999", "!{a=1}": "!",
		"{}": "}", "{a=1}": "", "{ a = !1.. , \"b c\"=..-3, d=5..1 }": "",
	} {
		from, to := scoresSyntax(v)
		got := ""
		if from >= 0 {
			got = v[from:to]
		}
		if got != want || from >= 0 && want == "" {
			t.Errorf("%q: failed at %q, want %q", v, got, want)
		}
	}
	out := &Output{}
	sc := &scanner{s: "@a[scores={kills=x}]", full: "/execute if entity @a[scores={kills=x}]", base: len("/execute if entity ")}
	if _, _, err := sc.selector(); err == nil {
		t.Fatal("no error")
	} else {
		err.report(out)
	}
	if m := out.Messages(); len(m) != 1 || m[0].Text != keySyntax || m[0].Params[0] != "es={kills=" || m[0].Params[1] != "x" || m[0].Params[2] != "}]" {
		t.Errorf("%+v", m)
	}
}

// TestScoresTwice checks scores may be given only once in a selector.
func TestScoresTwice(t *testing.T) {
	sc := &scanner{s: "@a[scores={a=1},scores={b=2}]", full: "@a[scores={a=1},scores={b=2}]"}
	_, _, err := sc.selector()
	if err == nil || err.key != keyDuplicateArg || len(err.params) != 1 || err.params[0] != "scores" {
		t.Errorf("got %+v", err)
	}
}
