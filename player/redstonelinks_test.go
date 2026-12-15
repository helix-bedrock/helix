package player

import (
	"testing"

	"github.com/helix-bedrock/helix/circuit"
	"github.com/helix-bedrock/world/cube"
)

// TestMergeLinks checks that links to one position merge into one, keeping the highest
// strength and every face, and that parts sort before wire and wire before blocks.
func TestMergeLinks(t *testing.T) {
	wire := cube.Pos{2, 0, 1}
	list := []redstoneLink{
		{pos: wire, strength: 13, faces: redstoneFaceBit("south"), kind: circuit.LinkWire},
		{pos: cube.Pos{1, -1, 0}, strength: 15, faces: redstoneFaceBit("down"), kind: circuit.LinkBlock},
		{pos: cube.Pos{4, 0, 2}, strength: 11, faces: redstoneFaceBit("south"), kind: circuit.LinkPart},
		{pos: wire, strength: 14, faces: redstoneFaceBit("west"), kind: circuit.LinkWire},
		{pos: cube.Pos{1, 0, 0}, strength: 15, faces: redstoneFaceBit("east"), kind: circuit.LinkWire},
	}
	got := mergeLinks(list)
	if len(got) != 4 {
		t.Fatalf("got %d links, want 4: %+v", len(got), got)
	}
	want := []cube.Pos{{4, 0, 2}, {1, 0, 0}, wire, {1, -1, 0}}
	for i, p := range want {
		if got[i].pos != p {
			t.Errorf("link %d at %v, want %v", i, got[i].pos, p)
		}
	}
	if w := got[2]; w.strength != 14 || w.faces != redstoneFaceBit("south")|redstoneFaceBit("west") {
		t.Errorf("merged wire = %+v, want strength 14, faces south and west", w)
	}
	parts, wires, blocks := splitLinks(got)
	if len(parts) != 1 || len(wires) != 2 || len(blocks) != 1 {
		t.Errorf("split %d parts, %d wires, %d blocks, want 1, 2, 1", len(parts), len(wires), len(blocks))
	}
}
