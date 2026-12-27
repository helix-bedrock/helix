package player

import (
	"testing"

	"github.com/helix-bedrock/helix/block/sculk"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// TestSculkCursorEventData checks the cursor events' compound tags: x, y, z ints, and charge
// and facing shorts on the charge event only.
func TestSculkCursorEventData(t *testing.T) {
	c := sculk.Cursor{Pos: cube.Pos{-300, -60, 70000}, Charge: 640, Faces: -2} // -2: a cursor on sculk
	decode := func(data []byte) map[string]any {
		var m map[string]any
		wrapped := append(append([]byte{10, 0}, data...), 0)
		if err := nbt.UnmarshalEncoding(wrapped, &m, nbt.NetworkLittleEndian); err != nil {
			t.Fatal(err)
		}
		return m
	}
	got := decode(cursorEventData(packet.LevelEventSculkCharge, c))
	if len(got) != 5 || got["x"] != int32(-300) || got["y"] != int32(-60) || got["z"] != int32(70000) ||
		got["charge"] != int16(640) || got["facing"] != int16(-2) {
		t.Fatalf("charge event %v", got)
	}
	got = decode(cursorEventData(packet.LevelEventSculkChargePop, c))
	if len(got) != 3 || got["x"] != int32(-300) || got["z"] != int32(70000) {
		t.Fatalf("pop event %v", got)
	}
}

// TestPlayerSculkCharge checks a player's death charges 7 per level up to 100, and nothing with
// keepInventory on.
func TestPlayerSculkCharge(t *testing.T) {
	p := testPlayer(t)
	p.attributes.set(attrLevel, 5)
	if got := p.sculkCharge(false); got != 35 {
		t.Fatalf("level 5 charge %d, want 35", got)
	}
	if got := p.sculkCharge(true); got != 0 {
		t.Fatalf("keepInventory charge %d, want 0", got)
	}
	p.attributes.set(attrLevel, 30)
	if got := p.sculkCharge(false); got != 100 {
		t.Fatalf("level 30 charge %d, want 100", got)
	}
}

// TestCatalystSaveLoad checks cursors survive a save and load with BDS's keys, and that a
// catalyst with no cursors saves no cursor list.
func TestCatalystSaveLoad(t *testing.T) {
	h := (&Host{}).putOn(&Server{})
	e := h.newSculkCatalyst()
	if _, ok := e.SaveData(cube.Pos{})[catalystCursorsTag]; ok {
		t.Fatal("empty catalyst saved a cursor list")
	}
	e.spread.AddCursors(cube.Pos{4, 5, 6}, 1200)
	e.spread.Cursors[1].Faces, e.spread.Cursors[1].Update, e.spread.Cursors[1].Decay = 3, 1, 0
	saved := e.SaveData(cube.Pos{1, 2, 3})
	list, _ := saved[catalystCursorsTag].([]any)
	first, _ := list[0].(map[string]any)
	if len(list) != 2 || len(first) != 7 || first["update"] != int16(0) || first["decay"] != int16(1) {
		t.Fatalf("saved %v", saved)
	}
	back := h.loadSculkCatalyst(saved)
	c := back.spread.Cursors
	if len(c) != 2 || c[0].Charge != 1000 || c[1].Charge != 200 || c[1].Faces != 3 || c[1].Update != 1 || c[1].Decay != 0 ||
		c[0].Pos != (cube.Pos{4, 5, 6}) {
		t.Fatalf("reloaded %+v", c)
	}
}

// TestSculkTakenDropsNoExperience checks a death a catalyst took drops no experience (the
// mob has no host, so dropping any would fail).
func TestSculkTakenDropsNoExperience(t *testing.T) {
	m := &Mob{sculkTaken: true, deathXP: 7, deathXPSet: true}
	m.dropExperience(nil)
}

// TestSculkCatalystStates checks against the vanilla registry: the bloom state the catalyst sets
// and its tick clears exists.
func TestSculkCatalystStates(t *testing.T) {
	h := testPlayer(t).s
	catalyst, ok := h.reg.Blocks.Block(blockname.SculkCatalyst)
	if !ok {
		t.Fatal("no sculk catalyst")
	}
	on := h.withState(catalyst, statename.Bloom, uint8(1))
	if on == catalyst || h.reg.Blocks.States(on)[statename.Bloom] != uint8(1) {
		t.Fatalf("bloom state %v", h.reg.Blocks.States(on))
	}
	if h.withState(on, statename.Bloom, uint8(0)) != catalyst {
		t.Fatal("bloom off is not the default catalyst")
	}
}
