package command

import "testing"

// TestStringWords checks which words a string argument takes, and the token a syntax error
// names, against a running BDS.
func TestStringWords(t *testing.T) {
	good := []string{".5", "1a", "a1", "1_a", "1e5", "0x1", "*", "a:b", "-a", "a-b", "_a", "a.", ".a", ".", "(a)", "?a", "true", "10.0.0.1", "1.2.3", "é", "1-2"}
	for _, w := range good {
		sc := scanner{s: w, full: w}
		if got, err := sc.text(); err != nil || got != w {
			t.Errorf("%s: got %q, %+v", w, got, err)
		}
	}
	quoted := map[string]string{`"1"`: "1", `""`: "", `"a b"`: "a b", `"@s"`: "@s"}
	for w, want := range quoted {
		sc := scanner{s: w, full: w}
		if got, err := sc.text(); err != nil || got != want {
			t.Errorf("%s: got %q, %+v", w, got, err)
		}
	}
	bad := map[string]string{
		"1": "1", "1.5": "1.5", "-1": "-1", "-1.5": "-1.5", "+1": "+1", "1.": "1.", "01": "01", "@s": "@s", "@": "@", "~": "~", "~1": "~1",
		`"a`: `"a`, `"a"b`: "b", "!a": "!", "a!b": "!", "a,b": ",", "a=b": "=", "a*": "*", "foo[": "[", "{a}": "{", ":a": ":", "#a": "#",
		"$a": "$a", "a/b": "/", "a@b": "@b", "a'b": "'b", "<a>": "<", "a;b": ";b", "|a": "|a", "a~b": "~", "99999999999999": "99999999999999", "-": "-",
	}
	for w, want := range bad {
		sc := scanner{s: w, full: w}
		if got, err := sc.text(); err == nil || w[err.start:err.end] != want {
			t.Errorf("%s: got %q, %+v, want an error at %q", w, got, err, want)
		}
	}
}
