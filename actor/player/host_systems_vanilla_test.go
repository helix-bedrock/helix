package player

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/server/plugin"
)

// TestToolSpeed checks the digger rules against BDS 1.26.60's mining table.
func TestToolSpeed(t *testing.T) {
	m, err := loadMining()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		item, block string
		speed       float32
		harvest     bool
	}{
		{"", "minecraft:stone", 1, false},
		{"minecraft:wooden_pickaxe", "minecraft:stone", 2, true},
		{"minecraft:wooden_pickaxe", "minecraft:diamond_ore", 2, false},
		{"minecraft:iron_pickaxe", "minecraft:diamond_ore", 6, true},
		{"minecraft:iron_pickaxe", "minecraft:obsidian", 6, false},
		{"minecraft:diamond_pickaxe", "minecraft:obsidian", 8, true},
		{"minecraft:wooden_pickaxe", "minecraft:dirt", 1, true},
		{"minecraft:wooden_shovel", "minecraft:dirt", 2, true},
	}
	for _, c := range cases {
		b := BreakInfo{Name: c.block, Item: ItemStack{Name: c.item, Count: 1}}
		if c.item == "" {
			b.Item = ItemStack{}
		}
		if got := m.toolSpeed(&b); got != c.speed || b.Harvest != c.harvest {
			t.Errorf("%s on %s: speed %v harvest %v, want %v %v", c.item, c.block, got, b.Harvest, c.speed, c.harvest)
		}
	}
}

// TestEfficiency checks Efficiency adds level²+1 only to a tool whose own
// speed applied.
func TestEfficiency(t *testing.T) {
	b := &BreakInfo{Enchantable: true}
	if got := efficiencySpeed(b, 3, 6); got != 16 {
		t.Errorf("efficiency III on 6: %v, want 16", got)
	}
	b.Enchantable = false
	if got := efficiencySpeed(b, 3, 1); got != 1 {
		t.Errorf("efficiency on a wrong tool: %v, want 1", got)
	}
}

// TestHasteConduit checks only the higher of Haste and Conduit Power
// counts, Haste on a tie.
func TestHasteConduit(t *testing.T) {
	p := &Player{effects: []ActiveEffect{{ID: EffectHaste, Amplifier: 0}, {ID: EffectConduitPower, Amplifier: 1}}}
	b := &BreakInfo{Player: p}
	if got := hasteSpeed(EffectHaste)(b, 0, 1); got != 1 {
		t.Errorf("haste under stronger conduit: %v, want 1", got)
	}
	if got := hasteSpeed(EffectConduitPower)(b, 1, 1); got != 1.4 {
		t.Errorf("conduit II: %v, want 1.4", got)
	}
	p.effects[1].Amplifier = 0
	if hasteCounts(p, EffectConduitPower, 0) || !hasteCounts(p, EffectHaste, 0) {
		t.Error("tie: haste must count, conduit not")
	}
}

// TestMiningEffects1_26_70 checks Haste, Conduit Power and Mining Fatigue change the break
// speed only, as BDS 1.26.70: no second multiplier on the progress a tick, and fatigue is
// 0.3 to the power of the level with no cap.
func TestMiningEffects1_26_70(t *testing.T) {
	for _, e := range vanillaEffects() {
		switch e.ID {
		case EffectHaste, EffectConduitPower, EffectMiningFatigue:
			if e.BreakSpeed == nil || e.BreakRate != nil {
				t.Errorf("effect %d: break speed set %v, break rate set %v; want speed only", e.ID, e.BreakSpeed != nil, e.BreakRate != nil)
			}
		}
	}
	b := &BreakInfo{Player: &Player{}}
	if got := hasteSpeed(EffectHaste)(b, 1, 10); got != 14 {
		t.Errorf("haste II: %v, want 14", got)
	}
	for amp, want := range []float32{0.3, 0.09, 0.027, 0.0081, 0.00243} {
		if got := fatigueSpeed(b, int32(amp), 1); math.Abs(float64(got-want)) > 1e-6 {
			t.Errorf("fatigue amplifier %d: %v, want %v", amp, got, want)
		}
	}
}

// TestDifficultyScaledFangs checks an evoker's fangs, dealt as the evoker's, scale with the
// difficulty as other mob hurts do (BDS 1.26.70); projectiles and owner-less fangs do not.
func TestDifficultyScaledFangs(t *testing.T) {
	cases := []struct {
		src  DamageSource
		want bool
	}{
		{DamageSource{Cause: DamageMagic, Mob: entityname.EvocationIllager}, true},
		{DamageSource{Cause: DamageEntityAttack, Mob: "minecraft:zombie"}, true},
		{DamageSource{Cause: causeProjectile, Mob: "minecraft:skeleton"}, false},
		{DamageSource{Cause: DamageMagic, Name: "entity.evocation_fang.name"}, false},
	}
	for _, c := range cases {
		if got := difficultyScaled(c.src); got != c.want {
			t.Errorf("%+v: scaled %v, want %v", c.src, got, c.want)
		}
	}
	for d, want := range []float32{0, 4, 6, 9} {
		if got := difficultyDamage(int32(d), fangDamage); got != want {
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

// TestWear checks BDS's durability rules from the dumped table.
func TestWear(t *testing.T) {
	bp, err := data.BreakPlaceData()
	if err != nil {
		t.Fatal(err)
	}
	g := &gameplay{durability: bp.Items}
	cases := []struct {
		item string
		time float32
		want int32
	}{
		{"minecraft:iron_pickaxe", 1.5, 1},
		{"minecraft:iron_pickaxe", 0, 0},
		{"minecraft:diamond_sword", 1.5, 2},
		{"minecraft:shears", 0, 1},
		{"minecraft:bow", 1.5, 0},
		{"minecraft:stick", 1.5, 0},
	}
	for _, c := range cases {
		if got := g.wear(&BreakInfo{Item: ItemStack{Name: c.item, Count: 1}, DestroyTime: c.time}); got != c.want {
			t.Errorf("%s on time %v: %d, want %d", c.item, c.time, got, c.want)
		}
	}
	if unbreakingChance(3) != 25 {
		t.Error("unbreaking III must be 25%")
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
