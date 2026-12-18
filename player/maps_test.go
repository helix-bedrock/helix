package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol/packet"
)

// TestMapForgetsGonePlayers checks that a map stops following a player who left with pixels
// still unsent, so its tracking list does not grow with every player who ever passed by.
func TestMapForgetsGonePlayers(t *testing.T) {
	g := &global{}
	g.list.Store(&[]*Player{})
	s := &Host{global: g}
	d := &mapData{tracked: map[int64]*mapTracked{7: {changed: true}}, carried: map[int64]int64{}}
	s.trackPlayers(d, 100)
	if len(d.tracked) != 0 {
		t.Fatalf("tracked %d players after they left, want 0", len(d.tracked))
	}
}

// TestLockedCopyRequestKeepsNoMap checks a client's locked copy at a cartography table is
// shown to it but not kept, so new IDs sent over and over add no maps to the world.
func TestLockedCopyRequestKeepsNoMap(t *testing.T) {
	p := testPlayer(t)
	p.flush = func() {}
	p.s.maps = newMapStore(nil)
	p.s.addMap(&mapData{id: 5, parent: -1, tracked: map[int64]*mapTracked{}})
	p.inventory.main[0] = withTag(ItemStack{Name: itemname.FilledMap, Count: 1}, mapTagUUID, int64(5))
	for id := int64(100); id < 110; id++ {
		handleMapCreateLockedCopy(p, &packet.MapCreateLockedCopy{OriginalMapID: 5, NewMapID: id})
	}
	if n := len(p.s.maps.maps); n != 1 {
		t.Fatalf("%d maps after 10 locked copy requests, want 1", n)
	}
}
