package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/circuit"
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

// TestLinkHasPath checks that only next-to parts and links with a path get a line: a part
// two blocks away with no path gets none.
func TestLinkHasPath(t *testing.T) {
	from := cube.Pos{0, 0, 0}
	for _, c := range []struct {
		l    redstoneLink
		want bool
	}{
		{redstoneLink{pos: cube.Pos{1, 0, 0}}, true},
		{redstoneLink{pos: cube.Pos{0, -1, 0}}, true},
		{redstoneLink{pos: from}, true},
		{redstoneLink{pos: cube.Pos{2, 0, 0}, pathLen: 1}, true},
		{redstoneLink{pos: cube.Pos{2, 0, 0}}, false},
		{redstoneLink{pos: cube.Pos{1, 0, 1}}, false},
	} {
		if got := linkHasPath(c.l, from); got != c.want {
			t.Errorf("link to %v with path %d: %v, want %v", c.l.pos, c.l.pathLen, got, c.want)
		}
	}
}

// TestPanelAt checks that the panel goes beside the block at eye height for a close player
// and above it for a far one.
func TestPanelAt(t *testing.T) {
	pos := cube.Pos{0, 64, 0}
	near := panelAt(pos, mgl32.Vec3{2.5, 65.62, 0.5}, 4, redstonePanelScale)
	if want := (mgl32.Vec3{0.5 + redstonePanelBeside, 65.62, 0.5}); !near.ApproxEqual(want) {
		t.Errorf("near panel at %v, want %v", near, want)
	}
	far := panelAt(pos, mgl32.Vec3{6.5, 65.62, 0.5}, 4, redstonePanelScale)
	if far[0] != 0.5 || far[2] != 0.5 || far[1] <= 65 {
		t.Errorf("far panel at %v, want above the block", far)
	}
}
