package circuit_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/server/registry"
)

// wireTicker returns a ticker over the vanilla registry, and its blocks.
func wireTicker(tb testing.TB) (*circuit.Ticker, *registry.Blocks) {
	tb.Helper()
	reg := regtest.Vanilla(tb)
	attached, err := attach.New(reg.Blocks)
	if err != nil {
		tb.Fatal(err)
	}
	t, err := circuit.NewTicker(reg, attached, nil, nil)
	if err != nil {
		tb.Fatal(err)
	}
	return t, reg.Blocks
}

// TestWireStateTable checks the remembered wire states against the registry lookup for
// every state of every block with wire connections, every set of connections, and for a
// block without them.
func TestWireStateTable(t *testing.T) {
	tk, blocks := wireTicker(t)
	states := 0
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := blocks.States(id)[statename.RedstoneNorth]; !ok && id != 1 {
			continue
		}
		states++
		for range 2 { // filled, then read from the table
			for i := range circuit.WireCombos {
				n, e, s, w := i/27, i/9%3, i/3%3, i%3
				if got, want := tk.WireStateOf(id, n, e, s, w), tk.LookupWireState(id, n, e, s, w); got != want {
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
	tk, blocks := wireTicker(b)
	var wire uint32
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := blocks.States(id)[statename.RedstoneNorth]; ok {
			wire = id
			break
		}
	}
	b.Run("lookup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.LookupWireState(wire, circuit.WireSide, circuit.WireNone, circuit.WireSide, circuit.WireUp)
		}
	})
	b.Run("table", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.WireStateOf(wire, circuit.WireSide, circuit.WireNone, circuit.WireSide, circuit.WireUp)
		}
	})
}

// TestWithTable checks with against the registry lookup for every state of every block,
// every state key and every value that key takes in the block's states, asked twice so
// the second answer comes from what was kept.
func TestWithTable(t *testing.T) {
	tk, blocks := wireTicker(t)
	values := map[string]map[string][]any{}  // block name -> key -> distinct values
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		name := blocks.Name(id)
		if values[name] == nil {
			values[name] = map[string][]any{}
		}
		for k, v := range blocks.States(id) {
			if !slices.Contains(values[name][k], v) {
				values[name][k] = append(values[name][k], v)
			}
		}
	}
	checked := 0
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		for k, vs := range values[blocks.Name(id)] {
			for range 2 {
				for _, v := range vs {
					if got, want := tk.With(id, k, v), tk.LookupWith(id, k, v); got != want {
						t.Fatalf("block %d %s=%v: %d, registry says %d", id, k, v, got, want)
					}
					checked++
				}
			}
		}
		// A key the block does not have, and a value of another type.
		if got := tk.With(id, "no_such_state", int32(1)); got != id {
			t.Fatalf("block %d with an unknown key became %d", id, got)
		}
	}
	t.Logf("%d answers checked", checked)
}

// BenchmarkWith is one state change of a block asked for again.
func BenchmarkWith(b *testing.B) {
	tk, blocks := wireTicker(b)
	var wire uint32
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		if _, ok := blocks.States(id)[statename.RedstoneNorth]; ok {
			wire = id
			break
		}
	}
	b.Run("lookup", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.LookupWith(wire, statename.RedstoneSignal, int32(7))
		}
	})
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			_ = tk.With(wire, statename.RedstoneSignal, int32(7))
		}
	})
}

// TestArmTable checks the arm table against the block names for every state.
func TestArmTable(t *testing.T) {
	tk, blocks := wireTicker(t)
	arms := 0
	for id := range uint32(blocks.Count()) { //nolint:gosec // registry IDs fit
		n := blocks.Name(id)
		want := n == blockname.PistonArmCollision || n == blockname.StickyPistonArmCollision
		if tk.IsArm(id) != want {
			t.Fatalf("state %d (%s): isArm %v, want %v", id, n, !want, want)
		}
		if want {
			arms++
		}
	}
	if arms == 0 || tk.IsArm(uint32(blocks.Count())) { //nolint:gosec // registry IDs fit
		t.Fatalf("%d arm states, or an unknown state is an arm", arms)
	}
}

// BenchmarkIsArm is a neighbour change asking whether a state is a piston's arm.
func BenchmarkIsArm(b *testing.B) {
	tk, blocks := wireTicker(b)
	stone, _ := blocks.Block(blockname.Stone)
	b.ReportAllocs()
	for b.Loop() {
		_ = tk.IsArm(stone)
	}
}
