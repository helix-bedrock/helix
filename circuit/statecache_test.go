package circuit

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/server/registry"
)

// wireTicker returns a ticker over the vanilla registry.
func wireTicker(tb testing.TB) *Ticker {
	tb.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		tb.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		tb.Fatal(err)
	}
	attached, err := attach.New(reg.Blocks)
	if err != nil {
		tb.Fatal(err)
	}
	t, err := NewTicker(reg, attached, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return t
}

// TestWireStateTable checks the remembered wire states against the registry lookup for
// every state of every block with wire connections, every set of connections, and for a
// block without them.
func TestWireStateTable(t *testing.T) {
	tk := wireTicker(t)
	states := 0
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := tk.blocks.States(id)[wireSides[0].state]; !ok && id != 1 {
			continue
		}
		states++
		for range 2 { // filled, then read from the table
			for i := range wireCombos {
				n, e, s, w := i/27, i/9%3, i/3%3, i%3
				if got, want := tk.wireStateOf(id, n, e, s, w), tk.lookupWireState(id, n, e, s, w); got != want {
					t.Fatalf("block %d connections %d %d %d %d: %d, registry says %d", id, n, e, s, w, got, want)
				}
			}
		}
	}
	if states < 2 {
		t.Fatalf("only %d states checked", states)
	}
}

// BenchmarkWireState is wire asking for its state once its table is filled.
func BenchmarkWireState(b *testing.B) {
	tk := wireTicker(b)
	var wire uint32
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := tk.blocks.States(id)[wireSides[0].state]; ok {
			wire = id
			break
		}
	}
	b.Run("lookup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.lookupWireState(wire, wireSide, wireNone, wireSide, wireUp)
		}
	})
	b.Run("table", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.wireStateOf(wire, wireSide, wireNone, wireSide, wireUp)
		}
	})
}

// TestWithTable checks with against the registry lookup for every state of every block,
// every state key and every value that key takes in the block's states, asked twice so
// the second answer comes from what was kept.
func TestWithTable(t *testing.T) {
	tk := wireTicker(t)
	values := map[string]map[string][]any{}     // block name -> key -> distinct values
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		name := tk.blocks.Name(id)
		if values[name] == nil {
			values[name] = map[string][]any{}
		}
		for k, v := range tk.blocks.States(id) {
			if !slices.Contains(values[name][k], v) {
				values[name][k] = append(values[name][k], v)
			}
		}
	}
	checked := 0
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		for k, vs := range values[tk.blocks.Name(id)] {
			for range 2 {
				for _, v := range vs {
					if got, want := tk.with(id, k, v), tk.lookupWith(id, k, v); got != want {
						t.Fatalf("block %d %s=%v: %d, registry says %d", id, k, v, got, want)
					}
					checked++
				}
			}
		}
		// A key the block does not have, and a value of another type.
		if got := tk.with(id, "no_such_state", int32(1)); got != id {
			t.Fatalf("block %d with an unknown key became %d", id, got)
		}
	}
	t.Logf("%d answers checked", checked)
}

// BenchmarkWith is one state change of a block asked for again.
func BenchmarkWith(b *testing.B) {
	tk := wireTicker(b)
	var wire uint32
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := tk.blocks.States(id)[wireSides[0].state]; ok {
			wire = id
			break
		}
	}
	b.Run("lookup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.lookupWith(wire, "redstone_signal", int32(7))
		}
	})
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.with(wire, "redstone_signal", int32(7))
		}
	})
}

// TestArmTable checks the arm table against the block names for every state.
func TestArmTable(t *testing.T) {
	tk := wireTicker(t)
	arms := 0
	for id := range uint32(tk.blocks.Count()) { //nolint:gosec // registry IDs fit
		n := tk.blocks.Name(id)
		want := n == blockname.PistonArmCollision || n == blockname.StickyPistonArmCollision
		if tk.isArm(id) != want {
			t.Fatalf("state %d (%s): isArm %v, want %v", id, n, !want, want)
		}
		if want {
			arms++
		}
	}
	if arms == 0 || tk.isArm(uint32(tk.blocks.Count())) { //nolint:gosec // registry IDs fit
		t.Fatalf("%d arm states, or an unknown state is an arm", arms)
	}
}

// BenchmarkIsArm is a neighbour change asking whether a state is a piston's arm.
func BenchmarkIsArm(b *testing.B) {
	tk := wireTicker(b)
	stone, _ := tk.blocks.Block("minecraft:stone")
	b.ReportAllocs()
	for b.Loop() {
		_ = tk.isArm(stone)
	}
}
