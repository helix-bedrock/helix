package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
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
	table, err := attach.New(reg.Blocks)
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
		if got := attach.TorchState(face); got != want {
			t.Errorf("torch on %v: got %s", face, got)
		}
	}
}

// vanillaTable is the rules for the vanilla blocks.
func vanillaTable(tb testing.TB) (*attach.Table, *registry.Registry) {
	tb.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		tb.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		tb.Fatal(err)
	}
	table, err := attach.New(reg.Blocks)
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
	*names.Inside(inside.Open()).Ruled = nil
	skips := *table.Inside(inside.Open()).Ruled
	var ruled int
	for id := range uint32(reg.Blocks.Count()) { //nolint:gosec // block state count
		if skips[id] {
			ruled++
			continue
		}
		// The region is never read for a block without a rule.
		if !names.Survives(nil, cube.Pos{}, cube.Pos{0, -1, 0}, id) {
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
	*names.Inside(inside.Open()).Ruled = nil
	for _, c := range []struct {
		name string
		t    *attach.Table
	}{{"table", table}, {"names", &names}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.t.Survives(nil, cube.Pos{}, cube.Pos{0, -1, 0}, wire)
			}
		})
	}
}

// TestRuleOf checks the per-state support rules give every state its block's rule by name.
func TestRuleOf(t *testing.T) {
	table, reg := vanillaTable(t)
	in := table.Inside(inside.Open())
	if in.Rule == nil {
		t.Fatal("support rules do not fit a byte")
	}
	for id := range uint32(reg.Blocks.Count()) { //nolint:gosec // block state count
		if got, want := table.RuleOf(id), in.Rules[reg.Blocks.Name(id)]; got != want {
			t.Fatalf("%s: rule %q, want %q", reg.Blocks.Name(id), got, want)
		}
	}
}

// TestHolds checks the kinds of hold on a top face: a fence holds a torch and a bed but no rail,
// a composter a bed but no torch, a dirt path nothing.
func TestHolds(t *testing.T) {
	table, reg := vanillaTable(t)
	for _, c := range []struct {
		name                    string
		center, edge, any, full bool
	}{
		{blockname.OakFence, true, false, true, false},
		{blockname.Composter, false, true, true, false},
		{blockname.GrassPath, false, false, false, false},
		{"minecraft:farmland", false, false, false, false},
		{blockname.Stone, true, true, true, true},
	} {
		b, ok := reg.Blocks.Block(c.name)
		if !ok {
			t.Fatalf("no %s", c.name)
		}
		for kind, want := range map[attach.Kind]bool{attach.Center: c.center, attach.Edge: c.edge, attach.Any: c.any, attach.Full: c.full} {
			if got := table.Holds(b, cube.FaceUp, kind); got != want {
				t.Errorf("%s kind %d: %v, want %v", c.name, kind, got, want)
			}
		}
	}
}

// BenchmarkWireOf reads redstone wire's support bits of the block below a wire: from the
// per-state table and by name, as it did before the table.
func BenchmarkWireOf(b *testing.B) {
	table, reg := vanillaTable(b)
	stone, _ := reg.Blocks.Block(blockname.Stone)
	for _, c := range []struct {
		name string
		f    func(uint32) uint8
	}{{"table", table.WireOf}, {"names", table.WireFlags}} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				c.f(stone)
			}
		})
	}
}

// TestWireTable checks the per-state wire bits match working them out by name for every state.
func TestWireTable(t *testing.T) {
	table, reg := vanillaTable(t)
	wire := table.Inside(inside.Open()).Wire
	for id := range uint32(reg.Blocks.Count()) { //nolint:gosec // block state count
		if got, want := wire[id], table.WireFlags(id); got != want {
			t.Fatalf("%s: wire bits %b, want %b", reg.Blocks.Name(id), got, want)
		}
	}
}
