package gamerule_test

import (
	"testing"

	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/world/mcdb/leveldat"
)

// TestStore puts every rule through level.dat and back, each with a value of its own.
func TestStore(t *testing.T) {
	var r gamerule.Rules
	rules := gamerule.Inside(inside.Open())
	for i := range rules {
		if rules[i].Bool != nil {
			*rules[i].Bool(&r) = i%2 == 0
		} else {
			*rules[i].Int(&r) = int32(i)
		}
	}
	var d leveldat.Data
	r.Save(&d)
	if got := gamerule.Load(&d); got != r {
		t.Fatalf("got %+v\nwant %+v", got, r)
	}
}

// TestChanged tells only of the rules that differ.
func TestChanged(t *testing.T) {
	var old gamerule.Rules
	r := old
	r.PVP, r.RandomTickSpeed = true, 3
	got := r.Changed(old)
	if len(got) != 2 || got[0].Name != "pvp" || got[0].Value != true || got[1].Value != uint32(3) {
		t.Fatalf("got %v", got)
	}
	if n := len(old.Changed(old)); n != 0 {
		t.Fatalf("%d changes between equal rules", n)
	}
}
