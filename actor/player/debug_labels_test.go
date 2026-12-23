package player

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
func labelRefresh(l *debugLabels, tick uint64, key debugLabelKey, secs map[debugSection]string, slots ...int) []protocol.PrimitiveShape {
	for sec, text := range secs {
		l.set(key, sec, []byte(text), strings.Count(text, "\n")+1, 0, mgl32.Vec3{1, 65, 1}, tick)
	}
	for _, s := range slots {
		l.sweep(s, tick)
	}
	sends := debugSendPerTick
	return l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, debugMaxLive)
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
	var l debugLabels
	key := debugEntityLabel(&world.Entity{})
	both := map[debugSection]string{debugSecMobInfo: "§bZombie\nhealth 20", debugSecPaths: "§aRandomStroll"}
	text := labelText(t, labelRefresh(&l, 1, key, both, debugSlotMobInfo, debugSlotPaths))
	if want := "§bZombie\nhealth 20\n" + debugLabelSeparator + "\n§aRandomStroll"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
	if got := labelRefresh(&l, 2, key, both, debugSlotMobInfo, debugSlotPaths); len(got) != 0 {
		t.Fatalf("unchanged label sent %d shapes, want 0", len(got))
	}
	goals := []byte("§aRandomStroll")
	if n := testing.AllocsPerRun(20, func() {
		l.set(key, debugSecPaths, goals, 1, 0, mgl32.Vec3{1, 65, 1}, 3)
		l.sweep(debugSlotPaths, 3)
		sends := debugSendPerTick
		l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, debugMaxLive)
	}); n != 0 {
		t.Fatalf("an unchanged refresh allocates %v times", n)
	}
	l.drop(debugSlotPaths)
	sends := debugSendPerTick
	text = labelText(t, l.flush(nil, mgl32.Vec3{0, 66, 0}, &sends, debugMaxLive))
	if text != "§bZombie\nhealth 20" {
		t.Fatalf("after paths off: %q, want the panel alone", text)
	}
	got := labelRefresh(&l, 4, key, nil, debugSlotMobInfo)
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
	var l debugLabels
	key := debugBlockLabel(cube.Pos{4, 64, 4})
	both := map[debugSection]string{debugSecLinks: "§eLever\n§fPowers:", debugSecBlockInfo: "§eminecraft:lever"}
	text := labelText(t, labelRefresh(&l, 1, key, both, debugSlotBlockInfo, debugSlotRedstone))
	if want := "§eminecraft:lever\n" + debugLabelSeparator + "\n§eLever\n§fPowers:"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
	if got := labelRefresh(&l, 2, key, both, debugSlotBlockInfo, debugSlotRedstone); len(got) != 0 {
		t.Fatalf("unchanged label sent %d shapes, want 0", len(got))
	}
	// The block info view looks elsewhere: its refresh no longer sets the section.
	links := map[debugSection]string{debugSecLinks: both[debugSecLinks]}
	text = labelText(t, labelRefresh(&l, 3, key, links, debugSlotBlockInfo, debugSlotRedstone))
	if text != "§eLever\n§fPowers:" {
		t.Fatalf("after block info left: %q, want the links panel alone", text)
	}
}

// TestDebugLabelRepeat checks that the same "in N t" from the redstone and redstone ticks
// views shows once.
func TestDebugLabelRepeat(t *testing.T) {
	var l debugLabels
	key := debugBlockLabel(cube.Pos{0, 64, 0})
	secs := map[debugSection]string{debugSecRedstone: "§bin 2 t", debugSecTicksWaiting: "§bin 2 t", debugSecTicksOrder: "§a1 §7=15"}
	text := labelText(t, labelRefresh(&l, 1, key, secs, debugSlotRedstone, debugSlotRedstoneTicks))
	if want := "§bin 2 t\n" + debugLabelSeparator + "\n§a1 §7=15"; text != want {
		t.Fatalf("merged text %q, want %q", text, want)
	}
}

// TestDebugLabelSlots checks the label sections' view slots against DebugViews.
func TestDebugLabelSlots(t *testing.T) {
	views := DebugViews()
	for slot, name := range map[int]string{debugSlotPaths: "paths", debugSlotMobInfo: mobInfoName, debugSlotRedstone: "redstone", debugSlotRedstoneTicks: redstoneTicksName, debugSlotBlockInfo: blockInfoName} {
		if views[slot].Name != name {
			t.Errorf("slot %d is %q, want %q", slot, views[slot].Name, name)
		}
	}
}
