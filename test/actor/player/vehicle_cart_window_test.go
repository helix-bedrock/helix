package player_test

import (
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// viewer is a player who has a cart's window open.
type viewer struct {
	*player.Player
	in *player.Inside
}

// take is what the client's request to take count items from the cart's slot to its cursor, where the server
// gave the stack that ID, is answered.
func (v viewer) take(count, slot byte, id, requestID int32) uint8 {
	place := func(container, slot byte, id int32) protocol.StackRequestSlotInfo {
		return protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: container}, Slot: slot, StackNetworkID: id}
	}
	a := &protocol.TakeStackRequestAction{}
	a.Count, a.Source, a.Destination = count, place(protocol.ContainerLevelEntity, slot, id), place(protocol.ContainerCursor, 0, 0)
	return v.in.StackRequest(protocol.ItemStackRequest{RequestID: requestID, Actions: []protocol.StackRequestAction{a}}).Status
}

// open opens the cart's window as a click on it does, and lets it be open for a while.
func (v viewer) open(t *testing.T, m *player.Minecart) {
	t.Helper()
	*v.in.Flush = func() {}
	playertest.Minecart(m).Use(v.Player)
	if !v.in.WindowOpen() {
		t.Fatal("the cart did not open")
	}
	v.in.OpenedAWhile()
}

// cartViewers makes a cart holding 10 emeralds in slot 0 and two players in survival with it open.
func cartViewers(t *testing.T, id string) (w *playertest.World, p, q viewer, m *player.Minecart) {
	t.Helper()
	w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
	at := mgl32.Vec3{10.5, float32(y) + 0.5, 10.5}
	m = w.Host.SpawnMinecart(w.Dim, id, at)
	other, in := w.Join(t, at, nil)
	p, q = viewer{w.Player, w.In}, viewer{other, in}
	*w.In.GameMode = player.GameModeSurvival
	w.Wait(t, func(*world.Region) bool { return m.Entity().Region() != nil })
	w.Run(func(r *world.Region) {
		m.Chest().Inventory(r).SetItem(0, player.ItemStack{Name: itemname.Emerald, Count: 10})
		p.open(t, m)
		q.open(t, m)
	})
	return w, p, q, m
}

func TestCartOpensAsBDSSays(t *testing.T) {
	t.Parallel()
	for id, want := range map[string]byte{
		entityname.ChestMinecart: byte(protocol.ContainerTypeContainer), entityname.HopperMinecart: byte(protocol.ContainerTypeHopper),
	} {
		w, y := playertest.OpenLine(t, blockname.Rail, rail(0))
		m := w.Host.SpawnMinecart(w.Dim, id, mgl32.Vec3{10.5, float32(y) + 0.5, 10.5})
		w.Wait(t, func(*world.Region) bool { return m.Entity().Region() != nil })
		var opened []byte
		*w.In.Unsent = func(pk packet.Packet) {
			if o, ok := pk.(*packet.ContainerOpen); ok {
				opened = append(opened, o.ContainerType)
			}
		}
		w.Run(func(*world.Region) { viewer{w.Player, w.In}.open(t, m) })
		if !slices.Equal(opened, []byte{want}) {
			t.Errorf("%s opens window %v, want %d", id, opened, want)
		}
	}
}

// What a client says about a cart's slots is checked against the server's.
func TestCartClientCannotLie(t *testing.T) {
	t.Parallel()
	w, p, _, m := cartViewers(t, entityname.HopperMinecart)
	w.Run(func(r *world.Region) {
		s := m.Chest().Inventory(r).Item(0)
		for name, status := range map[string]uint8{
			"wrong item ID":      p.take(1, 0, playertest.StackID(s)+1000, 1),
			"more than it holds": p.take(11, 0, playertest.StackID(s), 2),
			"nothing":            p.take(0, 0, playertest.StackID(s), 3),
			"an empty slot":      p.take(1, 1, playertest.StackID(s), 4),
			// A hopper cart has five slots; its chest type's array has more.
			"past its slots": p.take(1, 5, playertest.StackID(s), 5),
		} {
			if status == protocol.ItemStackResponseStatusOK {
				t.Errorf("%s was allowed", name)
			}
		}
		if got := m.Chest().Inventory(r).Item(0); got.Count != 10 || !p.in.Cursor().Empty() {
			t.Errorf("refused takes changed the cart to %+v, cursor %+v", got, p.in.Cursor())
		}
	})
}

// Two players on one stack: the second is held to what the first left.
func TestTwoPlayersCannotDoubleTakeFromCart(t *testing.T) {
	t.Parallel()
	w, p, q, m := cartViewers(t, entityname.ChestMinecart)
	w.Run(func(r *world.Region) {
		id := playertest.StackID(m.Chest().Inventory(r).Item(0))
		if status := p.take(10, 0, id, 1); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("first take: status %d", status)
		}
		if status := q.take(10, 0, id, 1); status == protocol.ItemStackResponseStatusOK {
			t.Error("the second player took the same stack")
		}
		if got, none := p.in.Cursor().Count, q.in.Cursor(); got != 10 || !none.Empty() {
			t.Errorf("cursors hold %d and %+v", got, none)
		}
		if !m.Chest().Inventory(r).Item(0).Empty() {
			t.Errorf("cart still holds %+v", m.Chest().Inventory(r).Item(0))
		}
	})
}

func TestTwoPlayersShareACartStack(t *testing.T) {
	t.Parallel()
	w, p, q, m := cartViewers(t, entityname.ChestMinecart)
	w.Run(func(r *world.Region) {
		id := playertest.StackID(m.Chest().Inventory(r).Item(0))
		if status := p.take(6, 0, id, 1); status != protocol.ItemStackResponseStatusOK {
			t.Fatalf("first take: status %d", status)
		}
		if status := q.take(6, 0, id, 1); status == protocol.ItemStackResponseStatusOK {
			t.Error("the second player took more than was left")
		}
		if status := q.take(4, 0, id, 2); status != protocol.ItemStackResponseStatusOK {
			t.Errorf("the second player could not take what was left: status %d", status)
		}
		total := int(p.in.Cursor().Count) + int(q.in.Cursor().Count) + int(m.Chest().Inventory(r).Item(0).Count)
		if total != 10 {
			t.Errorf("10 emeralds became %d", total)
		}
	})
}

// A broken cart spills its items once, and its window takes nothing more.
func TestBrokenCartWindowTakesNothing(t *testing.T) {
	t.Parallel()
	w, p, _, m := cartViewers(t, entityname.ChestMinecart)
	w.Run(func(r *world.Region) {
		id := playertest.StackID(m.Chest().Inventory(r).Item(0))
		m.Break(r, false)
		if status := p.take(10, 0, id, 1); status == protocol.ItemStackResponseStatusOK {
			t.Error("took from a broken cart")
		}
		if !p.in.Cursor().Empty() || p.in.WindowOpen() {
			t.Errorf("cursor %+v, window open %v", p.in.Cursor(), p.in.WindowOpen())
		}
	})
}

// A cart in another region is another core's, and one unloaded may already be saved: its
// slots in memory are out of reach, whatever window the player still has.
func TestCartInOtherRegionTakesNothing(t *testing.T) {
	t.Parallel()
	w, p, _, m := cartViewers(t, entityname.ChestMinecart)
	far := mcdb.ChunkPos{100, 100}
	ticket := w.Dim.KeepLoaded(world.Chunks(far), true)
	t.Cleanup(ticket.Release)
	regiontest.Wait(t, w.Dim, far, func(r *world.Region) bool { _, ok := r.ChunkTicked(far); return ok })
	var id int32
	w.Run(func(r *world.Region) {
		id = playertest.StackID(m.Chest().Inventory(r).Item(0))
		e := m.Entity()
		if !playertest.Ride(m).Move(world.Movement{Pos: mgl32.Vec3{1600.5, e.Position()[1], 1600.5}, Rot: e.Rotation(), Tick: e.Tick()}) {
			t.Error("the cart did not move")
		}
	})
	w.Wait(t, func(r *world.Region) bool {
		owner := m.Entity().Region()
		return owner != nil && owner != r
	})
	w.Run(func(*world.Region) {
		if status := p.take(10, 0, id, 1); status == protocol.ItemStackResponseStatusOK {
			t.Error("took from a cart in another region")
		}
		if !p.in.Cursor().Empty() {
			t.Errorf("cursor %+v", p.in.Cursor())
		}
		p.in.TickWindow()
		if p.in.WindowOpen() {
			t.Error("the window stayed open")
		}
	})
}

// A hopper taking from a cart that is open: what the window then takes is what is left.
func TestHopperAndPlayerShareACart(t *testing.T) {
	t.Parallel()
	w, p, _, m := cartViewers(t, entityname.ChestMinecart)
	w.Run(func(r *world.Region) {
		s := m.Chest().Inventory(r).Item(0)
		s.Count = 1
		m.Chest().Inventory(r).SetItem(0, s)
		if status := p.take(2, 0, playertest.StackID(m.Chest().Inventory(r).Item(0)), 1); status == protocol.ItemStackResponseStatusOK {
			t.Error("took more than the hopper left")
		}
	})
}
