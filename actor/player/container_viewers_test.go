package player

import (
	"maps"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// shownWindow is what a client has in the slots of the container it has open, by the packets it was sent.
type shownWindow struct {
	p     *Player
	slots map[uint32]shownSlot
}

// shownSlot is a stack as a client knows it.
type shownSlot struct {
	id, count int32
}

// shownOf is a stack as it should be shown.
func shownOf(s ItemStack) shownSlot {
	if s.Empty() {
		return shownSlot{}
	}
	return shownSlot{s.NetID, int32(s.Count)}
}

// send takes a packet in as a client does. What the player's own accepted request moved the client works out itself:
// the answer names each slot with what is in it now.
func (w *shownWindow) send(pk packet.Packet) {
	put := func(slot uint32, it protocol.ItemInstance) {
		w.slots[slot] = shownSlot{it.StackNetworkID, int32(it.Stack.Count)}
	}
	switch pk := pk.(type) {
	case *packet.InventoryContent:
		if pk.WindowID == uint32(w.p.window.id) {
			clear(w.slots)
			for i, it := range pk.Content {
				put(uint32(i), it) //nolint:gosec // slots are few
			}
		}
	case *packet.InventorySlot:
		if pk.WindowID == uint32(w.p.window.id) {
			put(pk.Slot, pk.NewItem)
		}
	case *packet.ItemStackResponse:
		for _, resp := range pk.Responses {
			if resp.Status != protocol.ItemStackResponseStatusOK {
				continue
			}
			for _, c := range resp.ContainerInfo {
				if c.Container.ContainerID == protocol.ContainerDynamic {
					continue
				}
				for _, s := range c.SlotInfo {
					ref, ok := w.p.slot(&w.p.requests.work, c.Container.ContainerID, s.Slot)
					if !ok {
						continue
					}
					if inv, slot := w.p.inventoryOf(ref); inv != nil && inv == w.p.window.inv {
						w.slots[uint32(slot)] = shownSlot{s.StackNetworkID, int32(s.Count)} //nolint:gosec // slots are few
					}
				}
			}
		}
	}
}

// check compares what the client shows with what its open container holds.
func (w *shownWindow) check(t *testing.T, seed, step int, did string) {
	t.Helper()
	if !w.p.window.open || w.p.window.inv == nil {
		return
	}
	for i, s := range w.p.window.inv.Items() {
		want, got := shownOf(s), w.slots[uint32(i)] //nolint:gosec // slots are few
		if got.count == 0 {
			got = shownSlot{}
		}
		if got != want {
			t.Errorf("seed %d step %d: %s\n player %d slot %d is shown %v, holds %v", seed, step, did, w.p.runtimeID, i, got, want)
		}
	}
}

// TestViewersSeeTheSame has two players move items at random in containers both have open, a chest boat among them,
// while hoppers fill and empty them: no item is made or lost, and each client is told every change.
func TestViewersSeeTheSame(t *testing.T) {
	var scene *conserveScene
	p, d := machineWorldOf(t, func(s *Setup) {
		_ = OnItemSpawn(s, func(e *ItemSpawnEvent) {
			if scene != nil {
				scene.count(scene.dropped, e.Item.stack, 1)
				e.Cancel()
			}
		}, Normal)
	})
	freeze(d)
	q := &Player{s: p.s, gameMode: GameModeSurvival, abilities: DefaultAbilities(), attributes: DefaultAttributes(), runtimeID: 1 << 30}
	q.entity = d.NewEntity(world.EntityConfig{UniqueID: 1 << 30, RuntimeID: 1 << 30, Pos: p.entity.Position()})
	d.Add(q.entity)
	names := []string{blockname.Chest, blockname.Chest, blockname.Hopper, blockname.Barrel, blockname.UndyedShulkerBox, blockname.Hopper, blockname.Barrel, blockname.BrewingStand}
	at := []cube.Pos{{4, 1, 4}, {5, 1, 4}, {4, 2, 4}, {4, 3, 4}, {8, 1, 8}, {8, 2, 8}, {11, 1, 8}, {13, 1, 4}}
	boat := p.s.SpawnBoat(d, 0, true, mgl32.Vec3{8.5, 3.1, 8.5}, 0)
	waitRegion(t, d, func(r *world.Region) bool { return q.entity.Region() == r && boat.entity.Region() == r })
	players := []*Player{p, q}
	shown := make([]*shownWindow, len(players))
	for i, v := range players {
		shown[i] = &shownWindow{p: v, slots: map[uint32]shownSlot{}}
		v.flush, v.unsent = func() {}, shown[i].send
	}
	accepted, together, brewed := 0, 0, false
	onRegion(d, func(r *world.Region) {
		if !p.s.cartsAt(r, at[5].Side(cube.FaceUp), nil, func(c *Chest) bool { return c == boat.chest }) {
			t.Error("the hopper does not reach the boat")
		}
	})
	for seed := range conserveSeeds {
		rng := rand.New(rand.NewPCG(uint64(seed), 11)) //nolint:gosec // a test's dice
		scenes := make([]*conserveScene, len(players))
		dropped := map[string]int{}
		for i, v := range players {
			scenes[i] = &conserveScene{p: v, rng: rng, at: at, dropped: dropped}
		}
		p.s.game.sys.DropItem = func(_ *Player, s ItemStack, _ DropWay) bool {
			scenes[0].count(dropped, s, 1)
			return true
		}
		runIn(t, d, func(r *world.Region) {
			scene = scenes[0]
			boat.chest.Inventory(r).Clear()
			clear(dropped)
			for i, pos := range at {
				r.SetBlock(pos, 0, p.s.reg.Blocks.Air())
				setNamed(t, p, r, pos, names[i], nil)
			}
			total := func() map[string]int {
				n := scenes[0].total(r)
				rest := conserveScene{p: q, dropped: map[string]int{}}
				for name, count := range rest.total(r) {
					n[name] += count
				}
				for _, s := range boat.chest.items {
					scenes[0].count(n, s, 1)
				}
				return n
			}
			for _, c := range scenes {
				c.fill(r)
			}
			clear(dropped)
			before := p.requests.next + q.requests.next
			was := total()
			for i := range conserveSteps {
				c := scenes[rng.IntN(len(scenes))]
				var did string
				switch stand := p.s.chestAt(r, at[len(at)-1]); {
				case rng.IntN(20) == 0 && !c.p.window.open:
					c.p.OpenContainer(r, boat.chest)
					did = "open boat"
				case rng.IntN(20) == 0:
					// Brewing uses items up, so the count starts again.
					for range rng.IntN(2 * container.BrewTicks) {
						stand.tickBrewing(r, stand.pos)
						brewed = brewed || stand.items[container.BrewBottleA].Meta != 0
					}
					was = total()
					did = "brew"
				case rng.IntN(60) == 0:
					for slot, s := range [...]ItemStack{container.BrewIngredient: {Name: blockname.NetherWart, Count: 9}, container.BrewBottleA: {Name: itemname.Potion, Count: 1}, container.BrewFuel: {Name: itemname.BlazePowder, Count: 3}} {
						if !s.Empty() {
							s.NetID = p.s.nextStackID()
							stand.Inventory(r).SetItem(slot, s)
						}
					}
					was = total()
					did = "fill stand"
				default:
					did = c.step(t, r)
				}
				if now := total(); !maps.Equal(was, now) {
					t.Errorf("seed %d step %d: %s\n was %v\n now %v", seed, i, did, was, now)
				}
				for _, w := range shown {
					w.check(t, seed, i, did)
				}
				if p.window.open && q.window.open && p.window.inv == q.window.inv {
					together++
				}
				if t.Failed() {
					return
				}
			}
			accepted += p.requests.next + q.requests.next - before
			p.leaveWindow(r, false)
			q.leaveWindow(r, false)
		})
		if t.Failed() {
			return
		}
	}
	if !brewed {
		t.Error("nothing was brewed")
	}
	if accepted < conserveSeeds*10 || together < conserveSeeds*10 {
		t.Fatalf("only %d requests were accepted and %d steps had both at one container", accepted, together)
	}
}
