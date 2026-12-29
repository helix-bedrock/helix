package skin_test

import (
	"crypto/sha512"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix/server/skin"
)

// TestGameText checks the form a model's sum is taken over: numbers, texts, the order of keys, and where a list gets
// a line for each value.
func TestGameText(t *testing.T) {
	ones := func(n int, between string) string { return strings.TrimSuffix(strings.Repeat("1"+between, n), between) }
	for in, want := range map[string]string{
		`{}`: "{}", `[]`: "[]", `[ [], {} ]`: "[ [], {} ]", `[[1,2],[3]]`: "[\n   [ 1, 2 ],\n   [ 3 ]\n]",
		`{"b":1,"a":{"c":null},"B":[true]}`:                         "{\n   \"B\" : [ true ],\n   \"a\" : {\n      \"c\" : null\n   },\n   \"b\" : 1\n}",
		`[1,1.0,0.1,-0.5,1e3,-0.0,-0]`:                              "[ 1, 1.0, 0.10, -0.50, 1000.0, -0.0, 0 ]",
		`[1e20,1.5e-7,1e-20]`:                                       "[ 1.000000000000000e+20, 1.500000000000000e-07, 9.999999999999999e-21 ]",
		`[0.30000000000000004,3.14159265358979,33.333333333333336]`: "[ 0.30, 3.141592653589790, 33.33333333333334 ]",
		`[18446744073709551615,-9223372036854775808]`:               "[ 18446744073709551615, -9223372036854775808 ]",
		`"q\"\/\\\n\u00e9\u0001\u001f"`:                             `"q\"/\\\né\u0001\u001F"`,
		// 23 values are 71 wide in all, 24 are 74.
		"[" + ones(23, ",") + "]": "[ " + ones(23, ", ") + " ]",
		"[" + ones(24, ",") + "]": "[\n   " + ones(24, ",\n   ") + "\n]",
	} {
		got, ok := skin.GameText([]byte(in), 1<<10)
		if !ok || string(got) != want+"\n" {
			t.Errorf("%s: %v\n%s\nwant\n%s", in, ok, got, want)
		}
	}
	for _, in := range []string{"", "{", "{} {}", "[1e999]"} {
		if got, ok := skin.GameText([]byte(in), 1<<10); ok {
			t.Errorf("%q is written as %q", in, got)
		}
	}
	// Each value of a deep list has a line as wide as the list is deep: the writer stops in time.
	const deep = 9000
	if _, ok := skin.GameText([]byte(strings.Repeat("[", deep)+ones(1<<20, ",")+strings.Repeat("]", deep)), 1<<20); ok {
		t.Error("a text far too long is written")
	}
}

// TestSoldModel checks that a bought skin is trusted with a model that is sold, however the client writes it, and is
// passed on in the game's own text; and that no other skin is.
func TestSoldModel(t *testing.T) {
	model := bones(`{"name":"x","pivot":[0,1.5,0]}`)
	text, ok := skin.GameText([]byte(model), 1<<10)
	if !ok {
		t.Fatal("the model is not written")
	}
	p := skin.DefaultPolicy()
	if p.Sold == nil || p.Sold(sha512.Sum512(text)) {
		t.Fatal("the default knows no sold models, or a made-up one")
	}
	p.TrustedOnly = true
	p.Sold = func(sum [sha512.Size]byte) bool { return sum == sha512.Sum512(text) }
	for name, c := range map[string]struct {
		model  string
		bought bool
		want   bool
	}{
		"sold": {model, true, true}, "sold, written otherwise": {strings.ReplaceAll(model, ",", " ,\n"), true, true},
		"not bought": {model, false, false}, "changed a little": {strings.Replace(model, "1.5", "1.6", 1), true, false},
	} {
		s := with("geometry.a", c.model)
		s.SkinID, s.PremiumSkin = name, c.bought
		out, _, err := p.Apply(s)
		if (err == nil) != c.want || (out.SkinID == name) != c.want {
			t.Errorf("%s: shown %q, %v", name, out.SkinID, err)
		}
		if c.want && (!out.Trusted || string(out.SkinGeometry) != string(text)) {
			t.Errorf("%s: trusted %v, passed on as %s", name, out.Trusted, out.SkinGeometry)
		}
	}
}
