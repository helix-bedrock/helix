package command

import (
	"reflect"
	"testing"
)

// TestBlockStates checks the block states argument and the place its syntax errors name.
func TestBlockStates(t *testing.T) {
	parse := func(s string) (BlockStates, *parseError) {
		return (&scanner{full: s, s: s}).blockStates()
	}
	got, err := parse(`["a:b"="x", "n"=-3 ,"on"=true]`)
	want := BlockStates{{"a:b", "x"}, {"n", int32(-3)}, {"on", true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err = parse("[]"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty list: %v, %v", got, err)
	}
	for in, bad := range map[string]string{`[a=x]`: "a", `["a":"x"]`: ":", `["a"=x]`: "x", `["a"="x"`: "", `["a"="x",]`: "]", `x`: "x"} {
		if _, err := parse(in); err == nil || in[err.start:err.end] != bad {
			t.Errorf("%s: %+v, want the error at %q", in, err, bad)
		}
	}
}
