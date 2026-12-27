package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob/evoker"
	"github.com/helix-bedrock/helix/server/plugin"
)

// TestDifficultyScaledFangs checks an evoker's fangs, dealt as the evoker's, scale with the
// difficulty as other mob hurts do (BDS 1.26.70); a mob's projectiles do too, potions and
// owner-less fangs do not.
func TestDifficultyScaledFangs(t *testing.T) {
	cases := []struct {
		src  DamageSource
		want bool
	}{
		{DamageSource{Cause: DamageMagic, Mob: entityname.EvocationIllager}, true},
		{DamageSource{Cause: DamageEntityAttack, Mob: "minecraft:zombie"}, true},
		{DamageSource{Cause: causeProjectile, Mob: "minecraft:skeleton"}, true},
		{DamageSource{Cause: DamageMagic, Mob: entityname.Witch, Potion: true}, false},
		{DamageSource{Cause: DamageMagic, Name: "entity.evocation_fang.name"}, false},
	}
	for _, c := range cases {
		if got := difficultyScaled(c.src); got != c.want {
			t.Errorf("%+v: scaled %v, want %v", c.src, got, c.want)
		}
	}
	for d, want := range []float32{0, 4, 6, 9} {
		if got := difficultyDamage(int32(d), evoker.Damage); got != want {
			t.Errorf("fang at difficulty %d: %v, want %v", d, got, want)
		}
	}
}

// TestEventOrder checks listeners run by priority, then registration
// order, and a panicking one does not stop the rest.
func TestEventOrder(t *testing.T) {
	owners := plugin.NewOwners(nil)
	var events []refresher
	var l listeners[BlockBreakEvent]
	var order []int
	l.add(owners.Get("a"), Late, func(*BlockBreakEvent) { order = append(order, 3) })
	l.add(owners.Get("b"), First, func(*BlockBreakEvent) { order = append(order, 1) })
	l.add(owners.Get("c"), First, func(*BlockBreakEvent) { panic("boom") })
	l.add(owners.Get("d"), Normal, func(e *BlockBreakEvent) { order = append(order, 2); e.Cancel() })
	l.freeze(&events)
	e := BlockBreakEvent{}
	l.fire(&e)
	if len(order) != 3 || order[0] != 1 || order[1] != 2 || order[2] != 3 || !e.Cancelled() {
		t.Errorf("order %v cancelled %v", order, e.Cancelled())
	}
	if n := owners.Get("c").Stats().Panics; n != 1 {
		t.Errorf("%d panics counted, want 1", n)
	}

	// A disabled plugin's listeners are not called, and nobody left means no event at all.
	owners.OnChange(events[0].refresh)
	order = nil
	owners.SetEnabled("b", false)
	l.fire(&BlockBreakEvent{})
	if len(order) != 2 || order[0] != 2 || order[1] != 3 {
		t.Errorf("order %v without b, want [2 3]", order)
	}
	for _, o := range owners.All() {
		owners.SetEnabled(o.Name(), false)
	}
	if l.Has() {
		t.Error("listeners left with every plugin disabled")
	}
	owners.SetEnabled("b", true)
	if !l.Has() {
		t.Error("no listener after enabling b")
	}
}

// TestOffGroundSlowdown checks the break speed is cut to a fifth while riding, even on the
// ground or flying, and otherwise only off the ground without flying, matching BDS 1.26.70.
func TestOffGroundSlowdown(t *testing.T) {
	cases := []struct{ riding, onGround, flying, want bool }{
		{false, true, false, false},
		{false, false, false, true},
		{false, false, true, false},
		{true, true, false, true},
		{true, false, true, true},
	}
	for _, c := range cases {
		if got := offGroundSlowdown(c.riding, c.onGround, c.flying); got != c.want {
			t.Errorf("riding %v on ground %v flying %v: %v, want %v", c.riding, c.onGround, c.flying, got, c.want)
		}
	}
}
