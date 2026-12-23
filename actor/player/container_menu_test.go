package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// TestMenu opens a menu, takes from it through the player's real requests, refused and let
// through, closes it and opens it again; a double chest's window waits for its stand-ins.
func TestMenu(t *testing.T) {
	t.Parallel()
	refuse := false
	var heard, closed []*Menu
	p, d := apiWorld(t, func(s *Setup) {
		_ = OnContainerItem(s, func(e *ContainerItemEvent) {
			heard = append(heard, e.Menu)
			if e.Chest != nil || e.Cart != nil || e.Boat != nil {
				t.Errorf("a menu's change held by %v %v %v", e.Chest, e.Cart, e.Boat)
			}
			if refuse {
				e.Cancel()
			}
		}, Normal)
		_ = OnContainerClose(s, func(e *ContainerCloseEvent) { closed = append(closed, e.Menu) }, Normal)
	})
	p.flush = func() {} // no client to flush to
	runIn(t, d, func(r *world.Region) {
		m := p.s.NewMenu(MenuChest, "Shop")
		if m.Kind() != MenuChest || m.Title() != "Shop" || m.Inventory().Size() != chestSize || m.Viewer() != nil {
			t.Errorf("made %v %q of %d slots, open for %v", m.Kind(), m.Title(), m.Inventory().Size(), m.Viewer())
		}
		m.Inventory().SetItem(4, ItemStack{Name: "minecraft:diamond", Count: 3})
		if !p.OpenMenu(m) {
			t.Fatal("not opened")
		}
		eyes := world.BlockAt(p.entity.Position())
		if m.Viewer() != p || p.window.inv != m.Inventory() || p.window.pos != eyes.Add(cube.Pos{0, menuAbove, 0}) || p.window.menuOpenIn != 0 {
			t.Errorf("open for %v at %v, inventory %v", m.Viewer(), p.window.pos, p.window.inv == m.Inventory())
		}
		if p.OpenMenu(p.s.NewMenu(MenuHopper, "")) {
			t.Error("a second window opened over the menu")
		}
		// As a player who has had the window open a while (player_steal.go).
		p.window.openTicks, p.takeCredits = takeOpenTicks, takeCreditMax
		takeOne := func(id int32) protocol.ItemStackResponse {
			return p.stackRequest(protocol.ItemStackRequest{RequestID: id, Actions: []protocol.StackRequestAction{
				take(1, slotInfo(containerLevelEntity, 4, m.Inventory().Item(4).netID), slotInfo(containerCursor, cursorSlot, 0)),
			}})
		}
		refuse = true
		if resp := takeOne(1); resp.Status == protocol.ItemStackResponseStatusOK || m.Inventory().Item(4).Count != 3 || !p.inventory.ui[cursorSlot].Empty() {
			t.Errorf("refused take: status %d, menu %+v, cursor %+v", resp.Status, m.Inventory().Item(4), p.inventory.ui[cursorSlot])
		}
		if len(heard) != 1 || heard[0] != m {
			t.Errorf("heard %v", heard)
		}
		refuse = false
		p.takeCredits = takeCreditMax
		if resp := takeOne(3); resp.Status != protocol.ItemStackResponseStatusOK || m.Inventory().Item(4).Count != 2 || p.inventory.ui[cursorSlot].Name != "minecraft:diamond" {
			t.Errorf("take: status %d, menu %+v, cursor %+v", resp.Status, m.Inventory().Item(4), p.inventory.ui[cursorSlot])
		}
		p.CloseWindow()
		if p.window.open || p.window.menu != nil || m.Viewer() != nil || len(closed) != 1 || closed[0] != m {
			t.Errorf("closed: window %v, menu %v, viewer %v, heard %v", p.window.open, p.window.menu, m.Viewer(), closed)
		}
		if !p.OpenMenu(m) {
			t.Error("not opened again")
		}
		p.CloseWindow()

		// A double chest: its window opens on the player's third tick.
		bank := p.s.NewMenu(MenuDoubleChest, "Bank")
		if bank.Inventory().Size() != 2*chestSize {
			t.Errorf("a double chest of %d slots", bank.Inventory().Size())
		}
		if !p.OpenMenu(bank) {
			t.Fatal("the double chest not opened")
		}
		if p.window.menuOpenIn != menuPairTicks || !p.window.open || p.window.menu != bank {
			t.Errorf("the double chest waits %d ticks, open %v", p.window.menuOpenIn, p.window.open)
		}
		for range menuPairTicks {
			p.tickChest()
		}
		if p.window.menuOpenIn != 0 || p.window.menu != bank {
			t.Errorf("after its wait, %d ticks left", p.window.menuOpenIn)
		}
		p.CloseWindow()
		if bank.Viewer() != nil || len(closed) != 3 || closed[2] != bank {
			t.Errorf("the double chest closed: viewer %v, heard %v", bank.Viewer(), closed)
		}
	})
}
