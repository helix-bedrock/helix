package player

import (
	"errors"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/worldmap"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestLockedCopyRequestKeepsNoMap checks a client's locked copy at a cartography table is
// shown to it but not kept, so new IDs sent over and over add no maps to the world.
func TestLockedCopyRequestKeepsNoMap(t *testing.T) {
	p := testPlayer(t)
	p.flush = func() {}
	p.s.maps = worldmap.NewStore(nil, p.s.log)
	p.s.maps.Add(worldmap.New(5, mcdb.Overworld))
	p.inventory.main[0] = ItemStack{Name: itemname.FilledMap, Count: 1}.WithTag(worldmap.TagID, int64(5))
	for id := int64(100); id < 110; id++ {
		handleMapCreateLockedCopy(p, &packet.MapCreateLockedCopy{OriginalMapID: 5, NewMapID: id})
	}
	if n := p.s.maps.Len(); n != 1 {
		t.Fatalf("%d maps after 10 locked copy requests, want 1", n)
	}
}

// TestRefusedLockKeepsNoMap checks a locked copy joins the world's maps only with the craft that makes it.
func TestRefusedLockKeepsNoMap(t *testing.T) {
	p, d := machineWorld(t)
	p.flush, p.unsent = func() {}, func(packet.Packet) {}
	p.s.maps = worldmap.NewStore(nil, p.s.log)
	p.s.maps.Add(worldmap.New(5, mcdb.Overworld))
	recipe := specialRecipeID(t, p, mapLockCartography)
	runIn(t, d, func(*world.Region) {
		p.window.open, p.window.kind = true, ContainerCartography
		p.inventory.ui[cartographyInputSlot] = withID(ItemStack{Name: itemname.FilledMap, Count: 1}.WithTag(worldmap.TagID, int64(5)), p.s.nextStackID)
		p.inventory.ui[cartographyAdditionalSlot] = withID(ItemStack{Name: blockname.GlassPane, Count: 1}, p.s.nextStackID)
		craft := &protocol.CraftRecipeStackRequestAction{RecipeNetworkID: recipe, NumberOfCrafts: 1}
		use := func(container, slot byte) protocol.StackRequestAction {
			a := &protocol.ConsumeStackRequestAction{}
			a.Count, a.Source = 1, slotInfo(container, slot, p.inventory.ui[slot].NetID)
			return a
		}
		// The craft alone uses nothing up and takes nothing: refused.
		if status := p.stackRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{craft}}).Status; status == protocol.ItemStackResponseStatusOK {
			t.Error("a craft that uses nothing was accepted")
		}
		if n := p.s.maps.Len(); n != 1 {
			t.Errorf("%d maps after a refused lock, want 1", n)
		}
		if status := p.stackRequest(protocol.ItemStackRequest{RequestID: -3, Actions: []protocol.StackRequestAction{
			craft, use(protocol.ContainerCartographyInput, cartographyInputSlot), use(protocol.ContainerCartographyAdditional, cartographyAdditionalSlot),
			take(1, slotInfo(containerCreatedOutput, createdOutputSlot, -3), slotInfo(containerCursor, cursorSlot, 0)),
		}}).Status; status != protocol.ItemStackResponseStatusOK {
			t.Errorf("locking a map: status %d", status)
		}
		made := p.s.maps.ByID(worldmap.ItemID(p.inventory.ui[cursorSlot]))
		if p.s.maps.Len() != 2 || made == nil || !made.Info().Locked {
			t.Errorf("%d maps after a lock, the item's is %v", p.s.maps.Len(), made)
		}
	})
}

// TestMapRequestsRepeated checks a client asking for the same map over and over is sent it
// once, and every map it asks for the first time.
func TestMapRequestsRepeated(t *testing.T) {
	p := testPlayer(t)
	p.flush = func() {}
	p.s.maps = worldmap.NewStore(nil, p.s.log)
	p.s.maps.Add(worldmap.New(5, mcdb.Overworld))
	p.s.maps.Add(worldmap.New(6, mcdb.Overworld))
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
	p.s.maps = worldmap.NewStore(st, p.s.log)
	made := p.s.maps.Create(p.s.Rand(), mcdb.Overworld, cube.Pos{}, 0)
	p.s.maps.Save()
	st.full = false
	p.s.maps.Save()
	if st.Keys[worldmap.Key(made.ID())] == nil {
		t.Fatal("the map was not saved once the disk had room again")
	}
}
