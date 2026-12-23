package command_test

import (
	"reflect"
	"testing"

	"github.com/helix-bedrock/helix/command"
)

// TestBlockStates checks the block states argument and the place its syntax errors name.
func TestBlockStates(t *testing.T) {
	parse := func(s string) (command.BlockStates, *command.ParseError) {
		return (&command.Scanner{Full: s, Line: s}).ReadBlockStates()
	}
	got, err := parse(`["a:b"="x", "n"=-3 ,"on"=true]`)
	want := command.BlockStates{{Name: "a:b", Value: "x"}, {Name: "n", Value: int32(-3)}, {Name: "on", Value: true}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
	if got, err = parse("[]"); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty list: %v, %v", got, err)
	}
	for in, bad := range map[string]string{`[a=x]`: "a", `["a":"x"]`: ":", `["a"=x]`: "x", `["a"="x"`: "", `["a"="x",]`: "]", `x`: "x"} {
		if _, err := parse(in); err == nil || in[err.Start:err.End] != bad {
			t.Errorf("%s: %+v, want the error at %q", in, err, bad)
		}
	}
}
