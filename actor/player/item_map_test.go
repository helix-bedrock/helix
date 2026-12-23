package player

import (
	"errors"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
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

// TestRefusedLockKeepsNoMap checks a locked copy joins the world's maps only with the craft that makes it.
func TestRefusedLockKeepsNoMap(t *testing.T) {
	p, d := machineWorld(t)
	p.flush, p.unsent = func() {}, func(packet.Packet) {}
	p.s.maps = newMapStore(nil)
	p.s.addMap(&mapData{id: 5, parent: -1, tracked: map[int64]*mapTracked{}})
	recipe := specialRecipeID(t, p, mapLockCartography)
	runIn(t, d, func(*world.Region) {
		p.window.open, p.window.kind = true, ContainerCartography
		p.inventory.ui[cartographyInputSlot] = withID(withTag(ItemStack{Name: itemname.FilledMap, Count: 1}, mapTagUUID, int64(5)), p.s.nextStackID)
		p.inventory.ui[cartographyAdditionalSlot] = withID(ItemStack{Name: blockname.GlassPane, Count: 1}, p.s.nextStackID)
		craft := &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipe, NumberOfCrafts: 1}
		use := func(container, slot byte) protocol.StackRequestAction {
			a := &protocol.ConsumeStackRequestAction{}
			a.Count, a.Source = 1, slotInfo(container, slot, p.inventory.ui[slot].netID)
			return a
		}
		// The craft alone uses nothing up and takes nothing: refused.
		if status := p.stackRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{craft}}).Status; status == protocol.ItemStackResponseStatusOK {
			t.Error("a craft that uses nothing was accepted")
		}
		if n := len(p.s.maps.maps); n != 1 {
			t.Errorf("%d maps after a refused lock, want 1", n)
		}
		if status := p.stackRequest(protocol.ItemStackRequest{RequestID: -3, Actions: []protocol.StackRequestAction{
			craft, use(protocol.ContainerCartographyInput, cartographyInputSlot), use(protocol.ContainerCartographyAdditional, cartographyAdditionalSlot),
			take(1, slotInfo(containerCreatedOutput, createdOutputSlot, -3), slotInfo(containerCursor, cursorSlot, 0)),
		}}).Status; status != protocol.ItemStackResponseStatusOK {
			t.Errorf("locking a map: status %d", status)
		}
		made := p.s.mapByID(mapID(p.inventory.ui[cursorSlot]))
		if len(p.s.maps.maps) != 2 || made == nil || !made.locked {
			t.Errorf("%d maps after a lock, the item's is %v", len(p.s.maps.maps), made)
		}
	})
}

// TestMapMarkerSpinsInNether checks that a marker faces where the player does, but turns on its
// own from its last rotation on a map of the Nether.
func TestMapMarkerSpinsInNether(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	if got := mapMarkerRotation(mcdb.Overworld, 90, 11, yes); got != 4 {
		t.Errorf("Overworld marker at %d, want 4", got)
	}
	for _, c := range []struct {
		last int16
		coin func() bool
		want byte
	}{{-1, no, 4}, {-1, yes, 5}, {11, no, 11}, {11, yes, 12}, {255, yes, 0}} {
		if got := mapMarkerRotation(mcdb.Nether, 90, c.last, c.coin); got != c.want {
			t.Errorf("Nether marker after %d at %d, want %d", c.last, got, c.want)
		}
	}
}

// TestMapRequestsRepeated checks a client asking for the same map over and over is sent it
// once, and every map it asks for the first time.
func TestMapRequestsRepeated(t *testing.T) {
	p := testPlayer(t)
	p.flush = func() {}
	p.s.maps = newMapStore(nil)
	p.s.addMap(&mapData{id: 5, parent: -1, tracked: map[int64]*mapTracked{}})
	p.s.addMap(&mapData{id: 6, parent: -1, tracked: map[int64]*mapTracked{}})
	sent := 0
	p.unsent = func(packet.Packet) { sent++ }
	for range 1000 {
		handleMapInfoRequest(p, &packet.MapInfoRequest{MapID: 5})
		handleMapInfoRequest(p, &packet.MapInfoRequest{MapID: 6})
	}
	if sent != 4 {
		t.Fatalf("%d packets for 2 maps asked for 1000 times, want 4", sent)
	}
}

// refusingStore is a level store that takes no keys while full is set.
type refusingStore struct {
	*levelStore
	full bool
}

// StoreLevel sets a key, or fails while the disk is full.
func (r *refusingStore) StoreLevel(key string, value []byte) error {
	if r.full {
		return errors.New("disk full")
	}
	return r.levelStore.StoreLevel(key, value)
}

// TestMapSavedAfterFullDisk checks a map the disk refused is written by the next save, though
// nobody drew on it in between.
func TestMapSavedAfterFullDisk(t *testing.T) {
	p := testPlayer(t)
	st := &refusingStore{levelStore: &levelStore{Keys: map[string][]byte{}}, full: true}
	p.s.maps = newMapStore(st)
	p.s.addMap(&mapData{id: 5, parent: -1, dirty: true})
	p.s.saveMaps()
	st.full = false
	p.s.saveMaps()
	if st.Keys[mapKey(5)] == nil {
		t.Fatal("the map was not saved once the disk had room again")
	}
}
