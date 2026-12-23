package player_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/effectname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestToolSpeed checks the digger rules against BDS 1.26.60's mining table.
func TestToolSpeed(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	cases := []struct {
		item, block string
		speed       float32
		harvest     bool
	}{
		{"", blockname.Stone, 1, false},
		{itemname.WoodenPickaxe, blockname.Stone, 2, true},
		{itemname.WoodenPickaxe, blockname.DiamondOre, 2, false},
		{itemname.IronPickaxe, blockname.DiamondOre, 6, true},
		{itemname.IronPickaxe, blockname.Obsidian, 6, false},
		{itemname.DiamondPickaxe, blockname.Obsidian, 8, true},
		{itemname.WoodenPickaxe, blockname.Dirt, 1, true},
		{itemname.WoodenShovel, blockname.Dirt, 2, true},
	}
	for _, c := range cases {
		b := player.BreakInfo{Name: c.block, Item: player.ItemStack{Name: c.item, Count: 1}}
		if c.item == "" {
			b.Item = player.ItemStack{}
		}
		if got := w.HostIn.Systems().ToolSpeed(&b); got != c.speed || b.Harvest != c.harvest {
			t.Errorf("%s on %s: speed %v harvest %v, want %v %v", c.item, c.block, got, b.Harvest, c.speed, c.harvest)
		}
	}
}

// TestEfficiency checks Efficiency adds level²+1 only to a tool whose own
// speed applied.
func TestEfficiency(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	efficiency, _ := w.Host.Enchantment(player.EnchantEfficiency)
	b := &player.BreakInfo{Enchantable: true}
	if got := efficiency.ToolSpeed(b, 3, 6); got != 16 {
		t.Errorf("efficiency III on 6: %v, want 16", got)
	}
	b.Enchantable = false
	if got := efficiency.ToolSpeed(b, 3, 1); got != 1 {
		t.Errorf("efficiency on a wrong tool: %v, want 1", got)
	}
}

// TestHasteConduit checks only the higher of Haste and Conduit Power
// counts, Haste on a tie.
func TestHasteConduit(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	*w.In.Flush = func() {}
	haste, conduit := effectNamed(t, w, effectname.Haste), effectNamed(t, w, effectname.ConduitPower)
	const long = 1000
	give := func(conduit int32) {
		w.Run(func(*world.Region) {
			p.ClearEffects()
			p.AddEffect(player.EffectHaste, 0, long)
			p.AddEffect(player.EffectConduitPower, conduit, long)
		})
	}
	give(1)
	b := &player.BreakInfo{Player: p}
	if got := haste.BreakSpeed(b, 0, 1); got != 1 {
		t.Errorf("haste under stronger conduit: %v, want 1", got)
	}
	if got := conduit.BreakSpeed(b, 1, 1); got != 1.4 {
		t.Errorf("conduit II: %v, want 1.4", got)
	}
	give(0)
	if c, h := conduit.BreakSpeed(b, 0, 1), haste.BreakSpeed(b, 0, 1); c != 1 || h != 1.2 {
		t.Errorf("tie: conduit %v, haste %v; want haste to count, conduit not", c, h)
	}
}

// effectNamed is the effect of that name.
func effectNamed(t *testing.T, w *playertest.World, name string) player.Effect {
	t.Helper()
	e, ok := w.Host.EffectNamed(name)
	if !ok {
		t.Fatalf("no effect %s", name)
	}
	return e
}

// TestMiningEffects1_26_70 checks Haste, Conduit Power and Mining Fatigue change the break
// speed only, as BDS 1.26.70: no second multiplier on the progress a tick, and fatigue is
// 0.3 to the power of the level with no cap.
func TestMiningEffects1_26_70(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	haste, fatigue := effectNamed(t, w, effectname.Haste), effectNamed(t, w, effectname.MiningFatigue)
	for _, e := range []player.Effect{haste, fatigue, effectNamed(t, w, effectname.ConduitPower)} {
		if e.BreakSpeed == nil || e.BreakRate != nil {
			t.Errorf("effect %d: break speed set %v, break rate set %v; want speed only", e.ID, e.BreakSpeed != nil, e.BreakRate != nil)
		}
	}
	b := &player.BreakInfo{Player: w.Player}
	if got := haste.BreakSpeed(b, 1, 10); got != 14 {
		t.Errorf("haste II: %v, want 14", got)
	}
	for amp, want := range []float32{0.3, 0.09, 0.027, 0.0081, 0.00243} {
		if got := fatigue.BreakSpeed(b, int32(amp), 1); math.Abs(float64(got-want)) > 1e-6 {
			t.Errorf("fatigue amplifier %d: %v, want %v", amp, got, want)
		}
	}
}

// TestWear checks BDS's durability rules from the dumped table.
func TestWear(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	cases := []struct {
		item string
		time float32
		want int32
	}{
		{itemname.IronPickaxe, 1.5, 1},
		{itemname.IronPickaxe, 0, 0},
		{itemname.DiamondSword, 1.5, 2},
		{itemname.Shears, 0, 1},
		{itemname.Bow, 1.5, 0},
		{itemname.Stick, 1.5, 0},
	}
	for _, c := range cases {
		if got := w.HostIn.Systems().Wear(&player.BreakInfo{Item: player.ItemStack{Name: c.item, Count: 1}, DestroyTime: c.time}); got != c.want {
			t.Errorf("%s on time %v: %d, want %d", c.item, c.time, got, c.want)
		}
	}
	if e, _ := w.Host.Enchantment(player.EnchantUnbreaking); e.DamageChance(3) != 25 {
		t.Error("unbreaking III must be 25%")
	}
}
