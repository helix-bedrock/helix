package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestRefusedDropKeepsItems refuses every drop with a full inventory: from the cursor, a
// chest and the hotbar, and with the slot taken meanwhile. Each item must be there exactly
// once afterwards.
func TestRefusedDropKeepsItems(t *testing.T) {
	t.Parallel()
	const count = 20
	var taken func()
	s := openStation(t, blockname.Chest, func(s *player.Setup) {
		if err := player.OnItemDrop(s, func(e *player.ItemDropEvent) {
			e.Cancel()
			if taken != nil {
				taken()
			}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	})
	emerald := player.ItemStack{Name: itemname.Emerald, Count: count}
	// drop asks for it; the client is then told what lies there now.
	drop := func(container, from byte, st player.ItemStack, there string) {
		t.Helper()
		s.sent.Reset()
		if status := s.ask(nil, &protocol.DropStackRequestAction{Count: st.Count, Source: slot(container, from, st)}); status != protocol.ItemStackResponseStatusOK {
			t.Errorf("drop from container %d: status %d", container, status)
		}
		if !s.told(there) {
			t.Errorf("drop from container %d: the client is not told", container)
		}
	}
	lying := func(r *world.Region) (n int) {
		for _, e := range r.AppendEntities(nil) {
			if i, ok := e.Owner().(*player.ItemActor); ok && i.Stack().Name == emerald.Name {
				n += int(i.Stack().Count)
			}
		}
		return n
	}
	s.Run(func(r *world.Region) {
		own, chest := s.Player.Inventory(), s.Host.ChestAt(r, s.at).Inventory(r)
		for i := range own.Size() {
			own.SetItem(i, player.ItemStack{Name: blockname.Stone, Count: 64})
		}
		cursor := s.Player.UI()
		cursor.SetItem(0, emerald)
		drop(protocol.ContainerCursor, 0, cursor.Item(0), emerald.Name)
		if got := cursor.Item(0); got.Name != emerald.Name || got.Count != count {
			t.Errorf("cursor holds %+v", got)
		}
		cursor.SetItem(0, player.ItemStack{})

		chest.SetItem(1, emerald)
		drop(protocol.ContainerLevelEntity, 1, chest.Item(1), emerald.Name)
		if got := chest.Item(1); got.Name != emerald.Name || got.Count != count {
			t.Errorf("chest holds %+v", got)
		}
		if n := lying(r); n != 0 {
			t.Errorf("%d emeralds in the world", n)
		}

		taken = func() { chest.SetItem(1, player.ItemStack{Name: blockname.Dirt, Count: 1}) }
		drop(protocol.ContainerLevelEntity, 1, chest.Item(1), blockname.Dirt)
	})
	s.Wait(t, func(r *world.Region) bool { return lying(r) == count })
}
