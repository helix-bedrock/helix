package circuit

import (
	"testing"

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
