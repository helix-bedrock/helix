package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// The slots of the player's own UI inventory, as a client numbers them.
const (
	anvilInputSlot    = 1
	enchantInputSlot  = 14
	enchantLapisSlot  = 15
	createdOutputSlot = 50
)

// station is a survival player at a block with a window, asking for items as a client does.
type station struct {
	*playertest.World
	// sent holds what the client was told.
	sent *regiontest.PacketLog
	// at is the block, one step from the player.
	at cube.Pos
}

// openStation places the block of that name beside the player and clicks it, with the listeners register adds.
func openStation(t *testing.T, name string, register func(s *player.Setup)) *station {
	t.Helper()
	return openStationOf(t, name, player.Start{Register: register})
}

// openStationOf is openStation for a player and host of st.
func openStationOf(t *testing.T, name string, st player.Start) *station {
	t.Helper()
	w := playertest.Open(t, st)
	s := &station{World: w, sent: &regiontest.PacketLog{}, at: cube.Pos{5, -1, 5}}
	w.Wait(t, func(r *world.Region) bool { return w.Player.Entity().Region() == r })
	w.Run(func(r *world.Region) {
		*w.In.Flush, *w.In.Unsent = func() {}, s.sent.Add
		w.Set(t, r, s.at, name, nil)
		w.Player.SetHeldSlot(emptySlot)
		w.In.Transact(&protocol.UseItemTransactionData{
			ActionType: protocol.UseItemActionClickBlock, TriggerType: protocol.TriggerTypePlayerInput, HotBarSlot: emptySlot,
			BlockPosition: protocol.BlockPos{int32(s.at[0]), int32(s.at[1]), int32(s.at[2])}, BlockFace: int32(cube.FaceUp),
			ClickedPosition: mgl32.Vec3{0.5, 0.75, 0.5},
		})
		w.In.OpenedAWhile()
	})
	if !w.In.WindowOpen() {
		t.Fatalf("no window at %s", name)
	}
	return s
}

// emptySlot is a hotbar slot with nothing in it at first.
const emptySlot = 8

// slot names a slot of a container and the stack in it, as a client does; the zero stack for an empty one.
func slot(container, slot byte, st player.ItemStack) protocol.StackRequestSlotInfo {
	return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot, StackNetworkID: playertest.StackID(st)}
}

// ask sends one request of the client and returns the status of the answer.
func (s *station) ask(names []string, actions ...protocol.StackRequestAction) uint8 {
	s.In.StackPacket(&packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{{RequestID: -1, FilterStrings: names, Actions: actions}}})
	answers := regiontest.Sent[*packet.ItemStackResponse](s.sent)
	if len(answers) == 0 {
		return protocol.ItemStackResponseStatusError
	}
	return answers[len(answers)-1].Responses[0].Status
}

// put gives the player st in the hotbar and moves it into a slot of the open window.
func (s *station) put(t *testing.T, st player.ItemStack, container, to byte) {
	t.Helper()
	if status := s.move(st, container, to); status != protocol.ItemStackResponseStatusOK {
		t.Fatalf("putting %s in slot %d of container %d: status %d", st.Name, to, container, status)
	}
}

// move is put with the status of the answer, whatever it is.
func (s *station) move(st player.ItemStack, container, to byte) uint8 {
	inv := s.Player.Inventory()
	inv.SetItem(emptySlot, st)
	a := &protocol.PlaceStackRequestAction{}
	a.Count = st.Count
	a.Source, a.Destination = slot(protocol.ContainerHotBar, emptySlot, inv.Item(emptySlot)), slot(container, to, player.ItemStack{})
	return s.ask(nil, a)
}

// consume is the client using up count of the stack in a slot of the window.
func (s *station) consume(count, container, from byte) *protocol.ConsumeStackRequestAction {
	a := &protocol.ConsumeStackRequestAction{}
	a.Count, a.Source = count, slot(container, from, s.Player.UI().Item(int(from)))
	return a
}

// takeResult is the client taking the one item it made into the empty hotbar slot.
func takeResult() *protocol.TakeStackRequestAction {
	a := &protocol.TakeStackRequestAction{}
	a.Count = 1
	a.Source, a.Destination = slot(protocol.ContainerCreatedOutput, createdOutputSlot, player.ItemStack{}), slot(protocol.ContainerHotBar, emptySlot, player.ItemStack{})
	return a
}

// isItem reports whether the network ID id is the item of that name.
func (s *station) isItem(id int32, name string) bool {
	want, ok := s.HostIn.ItemID(player.ItemStack{Name: name, Count: 1})
	return ok && id == want
}

// told reports whether the client was sent the item of that name in its inventory.
func (s *station) told(name string) bool {
	id, ok := s.HostIn.ItemID(player.ItemStack{Name: name, Count: 1})
	if !ok {
		return false
	}
	for _, pk := range s.sent.Packets() {
		switch pk := pk.(type) {
		case *packet.InventorySlot:
			if pk.NewItem.Stack.NetworkID == id {
				return true
			}
		case *packet.InventoryContent:
			for _, it := range pk.Content {
				if it.Stack.NetworkID == id {
					return true
				}
			}
		}
	}
	return false
}
