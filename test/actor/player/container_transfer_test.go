package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestContainerTransferEvent checks a hopper between two chests asks for each item it pulls
// and pushes, that a cancelled one stays, and that nothing is lost or made on the way.
func TestContainerTransferEvent(t *testing.T) {
	t.Parallel()
	top, mid, low := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}, cube.Pos{1, 68, 1}
	var pulls, pushes, wrong int
	w := playertest.Open(t, player.Start{Machines: true, Register: func(s *player.Setup) {
		if err := player.OnContainerTransfer(s, func(e *player.ContainerTransferEvent) {
			switch {
			case e.Item.Count != 1 || e.From == nil || e.To == nil || e.Region == nil:
				wrong++
			case e.FromPos == top && e.ToPos == mid:
				pulls++
				if e.Item.Name == itemname.Diamond {
					e.Cancel()
				}
			case e.FromPos == mid && e.ToPos == low:
				pushes++
			default:
				wrong++
			}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	w.Run(func(r *world.Region) {
		w.Set(t, r, top, blockname.Chest, nil)
		w.Set(t, r, mid, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
		w.Set(t, r, low, blockname.Chest, nil)
		inv := w.Host.ChestAt(r, top).Inventory(r)
		inv.SetItem(0, player.ItemStack{Name: itemname.Diamond, Count: 2})
		inv.SetItem(3, player.ItemStack{Name: itemname.Emerald, Count: 2})
	})
	w.Wait(t, func(r *world.Region) bool {
		c := w.Host.ChestAt(r, low)
		return c != nil && c.Inventory(r).Item(0).Count == 2
	})
	w.Run(func(r *world.Region) {
		if got := w.Host.ChestAt(r, top).Inventory(r).Item(0); got.Name != itemname.Diamond || got.Count != 2 {
			t.Errorf("a refused item left the chest: %+v", got)
		}
		if got := w.Host.ChestAt(r, low).Inventory(r).Item(0); got.Name != itemname.Emerald {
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
	for _, front := range []string{blockname.Chest, blockname.DecoratedPot} {
		at, to := cube.Pos{1, 70, 1}, cube.Pos{1, 69, 1}
		fired := 0
		w := playertest.Open(t, player.Start{Machines: true, Register: func(s *player.Setup) {
			if err := player.OnContainerTransfer(s, func(e *player.ContainerTransferEvent) {
				fired++
				if (e.To == nil) != (e.ToPot != nil) || (e.ToPot != nil) != (front == blockname.DecoratedPot) || e.ToPos != to || e.FromPos != at {
					t.Errorf("%s: event %+v", front, e)
				}
				e.Cancel()
			}, player.Normal); err != nil {
				t.Fatal(err)
			}
		}})
		w.Run(func(r *world.Region) {
			w.Set(t, r, at, blockname.Dropper, map[string]any{statename.FacingDirection: int32(0)})
			w.Set(t, r, to, front, nil)
			c := w.Host.ChestAt(r, at)
			c.Inventory(r).SetItem(4, player.ItemStack{Name: itemname.Emerald, Count: 2})
			block, _ := r.Block(at, 0)
			w.Host.Dispense(r, at, block)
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
	at := cube.Pos{1, 69, 1}
	fired, allow := 0, false
	var c *player.Chest
	w := playertest.Open(t, player.Start{Machines: true, Register: func(s *player.Setup) {
		if err := player.OnContainerPickup(s, func(e *player.ContainerPickupEvent) {
			fired++
			if e.Container != c || e.Pos != at || e.Item.Stack().Name != itemname.Emerald {
				t.Errorf("event %+v", e)
			}
			if !allow {
				e.Cancel()
			}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	}})
	w.Run(func(r *world.Region) {
		w.Set(t, r, at, blockname.Hopper, nil)
		c = w.Host.ChestAt(r, at)
	})
	w.Drop(player.ItemStack{Name: itemname.Emerald, Count: 3}, mgl32.Vec3{1.5, 70, 1.5}, mgl32.Vec3{})
	w.Wait(t, func(r *world.Region) bool {
		if !c.Inventory(r).Item(0).Empty() {
			t.Error("a refused item was taken in")
			return true
		}
		return fired >= 2
	})
	w.Run(func(*world.Region) { allow = true })
	w.Wait(t, func(r *world.Region) bool { return c.Inventory(r).Item(0).Count == 3 })
}
