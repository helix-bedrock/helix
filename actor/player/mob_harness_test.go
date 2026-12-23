package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
)

// TestHappyGhastHarnessRide harnesses an adult happy ghast, rides it, and steers it: with
// no input it stays put (no wandering, no endless drift), and the rider's look steers it
// forward, up and down.
func TestHappyGhastHarnessRide(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.s.setUpMobs()
	p.flush = func() {}
	freeze(d)
	var o *Mob
	var ok bool
	onRegion(d, func(*world.Region) {
		o, ok = p.s.SpawnMobEvent(d, "minecraft:happy_ghast", p.entity.Position().Add(mgl32.Vec3{3, 8, 0}), 0, "minecraft:spawn_adult")
	})
	if !ok {
		t.Fatal("no happy ghast")
	}
	wait := func(ticks int) {
		n := 0
		waitRegion(t, d, func(*world.Region) bool { n++; return n > ticks })
	}
	wait(5)
	h, _ := p.s.reg.Items.ByName(itemname.WhiteHarness)
	tx := &protocol.UseItemOnEntityTransactionData{HotBarSlot: int32(p.inventory.held)}
	tx.HeldItem.Stack.NetworkID = int32(h.ID)
	slot, _ := mob.EquipSlotByName("slot.armor.body")
	runIn(t, d, func(*world.Region) {
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.WhiteHarness, Count: 1}
		p.interactMob(o, tx)
		if got := o.items.stacks[slot].Name; got != itemname.WhiteHarness || !p.inventory.Held().Empty() {
			t.Fatalf("harness not worn: body %q, hand %q", got, p.inventory.Held().Name)
		}
	})
	wait(3)
	tx.HeldItem.Stack.NetworkID = 0
	runIn(t, d, func(*world.Region) { p.interactMob(o, tx) })
	wait(3)
	var riding, steered bool
	onRegion(d, func(*world.Region) { riding, steered = p.vehicle == o, o.m.Flag(state.FlagWASDFreeCameraControlled) })
	if !riding || !steered {
		t.Fatalf("not riding a camera-steered ghast: riding %v", riding)
	}
	pos := func() (v mgl32.Vec3) {
		onRegion(d, func(*world.Region) { b := o.m.Pos(); v = mgl32.Vec3{b.X, b.Y, b.Z} })
		return v
	}
	steer := func(pitch, fwd float32) mgl32.Vec3 {
		a := pos()
		n := 0
		waitRegion(t, d, func(*world.Region) bool { o.m.Steer(pitch, 0, 0, fwd, false, -1); n++; return n > 20 })
		return pos().Sub(a)
	}
	// Let what it had before the ride die down.
	steer(0, 0)
	steer(0, 0)
	if m := steer(0, 0); m.Len() > 0.1 {
		t.Fatalf("no input: moved %v", m)
	}
	if m := steer(0, 1); m[2] < 1 || m[1] > 0.1 || m[1] < -0.1 {
		t.Fatalf("level: moved %v", m)
	}
	if m := steer(-60, 1); m[1] < 0.5 {
		t.Fatalf("looking up: moved %v", m)
	}
	steer(0, 0)
	if m := steer(60, 1); m[1] > -0.5 {
		t.Fatalf("looking down: moved %v", m)
	}
}
