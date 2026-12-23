package player

import (
	"strconv"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// listenTransfers gives the host live transfer and pickup listeners after its Setup froze.
func listenTransfers(s *Host, transfer func(*ContainerTransferEvent), pickup func(*ContainerPickupEvent)) {
	owner := plugin.NewOwners(nil).Get("test")
	if transfer != nil {
		s.game.containerTransferEv.add(owner, Normal, transfer)
		s.game.containerTransferEv.freeze(new([]refresher))
	}
	if pickup != nil {
		s.game.containerPickupEv.add(owner, Normal, pickup)
		s.game.containerPickupEv.freeze(new([]refresher))
	}
}

// TestContainerTransferEvent checks a hopper between two chests asks for each item it pulls
// and pushes, that a cancelled one stays, and that nothing is lost or made on the way.
func TestContainerTransferEvent(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	top, mid, low := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	var pulls, pushes, wrong int
	onRegion(d, func(r *world.Region) {
		listenTransfers(p.s, func(e *ContainerTransferEvent) {
			switch {
			case e.Item.Count != 1 || e.From == nil || e.To == nil || e.Region == nil:
				wrong++
			case e.FromPos == top && e.ToPos == mid:
				pulls++
				if e.Item.Name == "minecraft:diamond" {
					e.Cancel()
				}
			case e.FromPos == mid && e.ToPos == low:
				pushes++
			default:
				wrong++
			}
		}, nil)
		setNamed(t, p, r, top, "minecraft:chest", nil)
		setNamed(t, p, r, mid, "minecraft:hopper", map[string]any{"facing_direction": int32(0)})
		setNamed(t, p, r, low, "minecraft:chest", nil)
		inv := p.s.chestAt(r, top).Inventory(r)
		inv.SetItem(0, ItemStack{Name: "minecraft:diamond", Count: 2})
		inv.SetItem(3, ItemStack{Name: "minecraft:emerald", Count: 2})
	})
	waitRegion(t, d, func(r *world.Region) bool {
		c := p.s.chestAt(r, low)
		return c != nil && c.Inventory(r).Item(0).Count == 2
	})
	onRegion(d, func(r *world.Region) {
		if got := p.s.chestAt(r, top).Inventory(r).Item(0); got.Name != "minecraft:diamond" || got.Count != 2 {
			t.Errorf("a refused item left the chest: %+v", got)
		}
		if got := p.s.chestAt(r, low).Inventory(r).Item(0); got.Name != "minecraft:emerald" {
			t.Errorf("the lower chest holds %+v", got)
		}
		if pulls < 3 || pushes != 2 || wrong != 0 {
			t.Errorf("%d pulls, %d pushes, %d wrong events", pulls, pushes, wrong)
		}
	})
}

// TestRefusedDropperKeepsItem checks a dropper told not to fill the container in front keeps
// its item instead of throwing it out, and that a decorated pot is named as one.
func TestRefusedDropperKeepsItem(t *testing.T) {
	t.Parallel()
	for _, front := range []string{"minecraft:chest", "minecraft:decorated_pot"} {
		p, d := machineWorld(t)
		at, to := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}
		onRegion(d, func(r *world.Region) {
			fired := 0
			listenTransfers(p.s, func(e *ContainerTransferEvent) {
				fired++
				if (e.To == nil) != (e.ToPot != nil) || (e.ToPot != nil) != (front == "minecraft:decorated_pot") || e.ToPos != to || e.FromPos != at {
					t.Errorf("%s: event %+v", front, e)
				}
				e.Cancel()
			}, nil)
			setNamed(t, p, r, at, "minecraft:dropper", map[string]any{"facing_direction": int32(0)})
			setNamed(t, p, r, to, front, nil)
			c := p.s.chestAt(r, at)
			c.Inventory(r).SetItem(4, ItemStack{Name: "minecraft:emerald", Count: 2})
			block, _ := r.Block(at, 0)
			p.s.Dispense(r, at, block)
			if got := c.Inventory(r).Item(4).Count; got != 2 || fired != 1 {
				t.Errorf("%s: the dropper holds %d after %d events", front, got, fired)
			}
		})
	}
}

// TestContainerPickupEvent checks a hopper asks before it takes an item from the world, and
// leaves a refused one there.
func TestContainerPickupEvent(t *testing.T) {
	t.Parallel()
	p, d := machineWorld(t)
	at := cube.Pos{1, 69, 1}
	fired, allow := 0, false
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, "minecraft:hopper", nil)
		c = p.s.chestAt(r, at)
		listenTransfers(p.s, nil, func(e *ContainerPickupEvent) {
			fired++
			if e.Container != c || e.Pos != at || e.Item.Stack().Name != "minecraft:emerald" {
				t.Errorf("event %+v", e)
			}
			if !allow {
				e.Cancel()
			}
		})
	})
	p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 3}, mgl32.Vec3{1.5, 70, 1.5}, mgl32.Vec3{}, 0, 0)
	waitRegion(t, d, func(r *world.Region) bool {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("a refused item was taken in")
			return true
		}
		return fired >= 2
	})
	onRegion(d, func(*world.Region) { allow = true })
	waitRegion(t, d, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 3 })
}

// BenchmarkContainerTransfer moves one item between two hoppers' slots and back, with no
// listener and with 50 plugins': 0 allocs/op beyond none for the event.
func BenchmarkContainerTransfer(b *testing.B) {
	for _, plugins := range []int{0, 50} {
		b.Run("plugins="+strconv.Itoa(plugins), func(b *testing.B) {
			s := &Host{game: &gameplay{}}
			owners := plugin.NewOwners(nil)
			for i := range plugins {
				s.game.containerTransferEv.add(owners.Get(strconv.Itoa(i)), Normal, func(e *ContainerTransferEvent) {
					if e.Item.Count != 1 {
						e.Cancel()
					}
				})
			}
			s.game.containerTransferEv.freeze(new([]refresher))
			from, to := &Chest{s: s}, &Chest{s: s, pos: cube.Pos{0, 1, 0}}
			item := ItemStack{Name: "minecraft:emerald", Count: 5}
			b.ReportAllocs()
			for b.Loop() {
				if !s.mayTransfer(nil, from.holder(), to.holder(), item) {
					b.Fatal("refused")
				}
			}
		})
	}
}
