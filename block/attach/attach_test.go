package attach

import (
	"testing"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
)

func TestSupports(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	table, err := New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		face cube.Face
		want bool
	}{
		{"minecraft:stone", cube.FaceNorth, true},
		{"minecraft:oak_fence", cube.FaceUp, true},
		{"minecraft:oak_fence", cube.FaceNorth, false},
		{"minecraft:chest", cube.FaceUp, false},
		{"minecraft:hopper", cube.FaceUp, true},
		{"minecraft:oak_leaves", cube.FaceUp, false},
	} {
		b, ok := reg.Blocks.Block(c.name)
		if !ok {
			t.Fatal(c.name)
		}
		if got := table.Supports(b, c.face); got != c.want {
			t.Errorf("%s %v: got %v", c.name, c.face, got)
		}
	}
	for face, want := range map[cube.Face]string{cube.FaceNorth: "south", cube.FaceSouth: "north", cube.FaceWest: "east", cube.FaceEast: "west", cube.FaceUp: "top"} {
		if got := TorchState(face); got != want {
			t.Errorf("torch on %v: got %s", face, got)
		}
	}
}

// vanillaTable is the rules for the vanilla blocks.
func vanillaTable(tb testing.TB) (*Table, *registry.Registry) {
	tb.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		tb.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		tb.Fatal(err)
	}
	table, err := New(reg.Blocks)
	if err != nil {
		tb.Fatal(err)
	}
	return table, reg
}

// TestRuledBlocks checks the per-state shortcut of survives: every block state it skips is one
// the name checks let survive any neighbour change.
func TestRuledBlocks(t *testing.T) {
	table, reg := vanillaTable(t)
	names := *table
	names.ruled = nil
	var ruled int
	for id := range uint32(reg.Blocks.Count()) { //nolint:gosec // block state count
		if table.ruled[id] {
			ruled++
			continue
		}
		// The region is never read for a block without a rule.
		if !names.survives(nil, cube.Pos{}, cube.Pos{0, -1, 0}, id) {
			t.Fatalf("%s has a rule but is skipped", reg.Blocks.Name(id))
		}
	}
	if ruled == 0 {
		t.Fatal("no block has a rule")
	}
}

// BenchmarkSurvivesUnruled runs survives for redstone wire, which has no rule, as every
// neighbour change next to a wire does: with the per-state table and with the name checks.
func BenchmarkSurvivesUnruled(b *testing.B) {
	table, reg := vanillaTable(b)
	wire, _ := reg.Blocks.Block("minecraft:redstone_wire")
	names := *table
	names.ruled = nil
	for _, c := range []struct {
		name string
		t    *Table
	}{{"table", table}, {"names", &names}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.t.survives(nil, cube.Pos{}, cube.Pos{0, -1, 0}, wire)
			}
		})
	}
}

// TestRuleOf checks the per-state support rules give every state its block's rule by name.
func TestRuleOf(t *testing.T) {
	table, reg := vanillaTable(t)
	if table.rule == nil {
		t.Fatal("support rules do not fit a byte")
	}
	for id := range uint32(reg.Blocks.Count()) { //nolint:gosec // block state count
		if got, want := table.ruleOf(id), table.rules[reg.Blocks.Name(id)]; got != want {
			t.Fatalf("%s: rule %q, want %q", reg.Blocks.Name(id), got, want)
		}
	}
}
