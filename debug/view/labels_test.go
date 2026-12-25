package view

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// labelRefresh runs one manager tick of labels: each section in secs is set again by its
// view's refresh (text by section), the views in slots are swept, and the labels flushed.
func labelRefresh(l *labels, tick uint64, key LabelKey, secs map[Section]string, slots ...int) []protocol.PrimitiveShape {
	for sec, text := range secs {
		l.set(key, sec, []byte(text), strings.Count(text, "\n")+1, 0, mgl32.Vec3{1, 65, 1}, tick)
	}
	for _, s := range slots {
		l.sweep(s, tick)
	}
	sends := sendPerTick
	return l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, maxLive)
}

// labelText is the text of the one text shape in shapes, failing otherwise.
func labelText(t *testing.T, shapes []protocol.PrimitiveShape) string {
	t.Helper()
	if len(shapes) != 1 {
		t.Fatalf("sent %d shapes, want 1", len(shapes))
	}
	ts, ok := shapes[0].ExtraShapeData.(*protocol.TextShape)
	if !ok {
		t.Fatalf("sent %T, want a text shape", shapes[0].ExtraShapeData)
	}
	return ts.Text
}

// TestDebugLabelEntity checks that the mob info panel and the goal text on one mob are one
// text shape, panel first; that nothing is resent when nothing changed; and that turning the
// paths view off leaves the panel alone, then nothing.
func TestDebugLabelEntity(t *testing.T) {
	var l labels
	key := EntityLabel(&world.Entity{})
	both := map[Section]string{SecMobInfo: "§bZombie\nhealth 20", SecPaths: "§aRandomStroll"}
	text := labelText(t, labelRefresh(&l, 1, key, both, slotMobInfo, slotPaths))
	if want := "§bZombie\nhealth 20\n" + labelSeparator + "\n§aRandomStroll"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
	if got := labelRefresh(&l, 2, key, both, slotMobInfo, slotPaths); len(got) != 0 {
		t.Fatalf("unchanged label sent %d shapes, want 0", len(got))
	}
	goals := []byte("§aRandomStroll")
	if n := testing.AllocsPerRun(20, func() {
		l.set(key, SecPaths, goals, 1, 0, mgl32.Vec3{1, 65, 1}, 3)
		l.sweep(slotPaths, 3)
		sends := sendPerTick
		l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, maxLive)
	}); n != 0 {
		t.Fatalf("an unchanged refresh allocates %v times", n)
	}
	l.drop(slotPaths)
	sends := sendPerTick
	text = labelText(t, l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, maxLive))
	if text != "§bZombie\nhealth 20" {
		t.Fatalf("after paths off: %q, want the panel alone", text)
	}
	got := labelRefresh(&l, 4, key, nil, slotMobInfo)
	if len(got) != 1 || l.live() != 0 {
		t.Fatalf("after the panel went: sent %v, %d live; want one removal, 0 live", got, l.live())
	}
	if _, ok := got[0].ExtraShapeData.(*protocol.LastShape); !ok {
		t.Fatalf("after the panel went: sent %T, want a removal", got[0].ExtraShapeData)
	}
}

// TestDebugLabelBlock checks that the block info panel and the redstone links panel on one
// block are one text shape, block info first, and that a view that stops labelling the block
// leaves the other's section.
func TestDebugLabelBlock(t *testing.T) {
	var l labels
	key := BlockLabel(cube.Pos{4, 64, 4})
	both := map[Section]string{secLinks: "§eLever\n§fPowers:", secBlockInfo: "§eminecraft:lever"}
	text := labelText(t, labelRefresh(&l, 1, key, both, slotBlockInfo, slotRedstone))
	if want := "§eminecraft:lever\n" + labelSeparator + "\n§eLever\n§fPowers:"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
	if got := labelRefresh(&l, 2, key, both, slotBlockInfo, slotRedstone); len(got) != 0 {
		t.Fatalf("unchanged label sent %d shapes, want 0", len(got))
	}
	// The block info view looks elsewhere: its refresh no longer sets the section.
	links := map[Section]string{secLinks: both[secLinks]}
	text = labelText(t, labelRefresh(&l, 3, key, links, slotBlockInfo, slotRedstone))
	if text != "§eLever\n§fPowers:" {
		t.Fatalf("after block info left: %q, want the links panel alone", text)
	}
}

// TestDebugLabelRepeat checks that the same "in N t" from the redstone and redstone ticks
// views shows once.
func TestDebugLabelRepeat(t *testing.T) {
	var l labels
	key := BlockLabel(cube.Pos{0, 64, 0})
	secs := map[Section]string{secRedstone: "§bin 2 t", secTicksWaiting: "§bin 2 t", secTicksOrder: "§a1 §7=15"}
	text := labelText(t, labelRefresh(&l, 1, key, secs, slotRedstone, slotRedstoneTicks))
	if want := "§bin 2 t\n" + labelSeparator + "\n§a1 §7=15"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
}

// TestDebugLabelSlots checks the label sections' view slots against Views.
func TestDebugLabelSlots(t *testing.T) {
	views := Views()
	for slot, name := range map[int]string{slotPaths: "paths", slotMobInfo: MobInfoName, slotRedstone: "redstone", slotRedstoneTicks: redstoneTicksName, slotBlockInfo: blockInfoName} {
		if views[slot].Name != name {
			t.Errorf("slot %d is %q, want %q", slot, views[slot].Name, name)
		}
	}
}
