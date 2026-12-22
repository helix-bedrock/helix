package player

import (
	"testing"

	"github.com/helix-bedrock/helix/server/plugin"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestDropSlots checks what a death takes: vanishing items go without a drop,
// items kept on death stay, the rest is thrown.
func TestDropSlots(t *testing.T) {
	p := testPlayer(t)
	var thrown []string
	p.s.game = &gameplay{}
	p.s.game.enchants = plugin.Map(map[int16]*Enchantment{enchantVanishing: {ID: enchantVanishing, VanishesOnDeath: true}})
	p.s.game.sys.DropItem = func(_ *Player, s ItemStack, randomly bool) bool {
		if !randomly {
			t.Error("a death throws at random")
		}
		thrown = append(thrown, s.Name)
		return true
	}
	slots := []ItemStack{
		{Name: "minecraft:stone", Count: 1},
		{Name: "minecraft:dirt", Count: 1, Tag: map[string]any{nbtkey.KeepOnDeath: uint8(1)}},
		{Name: "minecraft:emerald", Count: 1, Tag: map[string]any{"ench": []any{map[string]any{"id": enchantVanishing}}}},
	}
	p.dropSlots(slots, true)
	if !slots[2].Empty() || slots[0].Empty() || len(thrown) != 0 {
		t.Fatalf("vanishing pass: %v, thrown %v", slots, thrown)
	}
	p.dropSlots(slots, false)
	if !slots[0].Empty() || slots[1].Empty() || len(thrown) != 1 || thrown[0] != "minecraft:stone" {
		t.Fatalf("drop pass: %v, thrown %v", slots, thrown)
	}
}

func TestDeathMessage(t *testing.T) {
	for _, c := range []struct {
		src  DamageSource
		fall float32
		want string
	}{
		{DamageSource{Cause: DamageFall}, 5, "death.attack.fall"},
		{DamageSource{Cause: DamageFall}, 5.1, "death.fell.accident.generic"},
		{DamageSource{Cause: DamageDrowning}, 0, "death.attack.drown"},
		{DamageSource{Cause: DamageVoid}, 40, "death.attack.outOfWorld"},
		{DamageSource{Cause: DamageBlockExplosion}, 0, "death.attack.explosion.by.bed"},
		{DamageSource{Cause: DamageEntityExplosion}, 0, "death.attack.explosion"},
		{DamageSource{Cause: DamageEntityExplosion, Name: "%entity.creeper.name"}, 0, "death.attack.explosion.player"},
		{DamageSource{Cause: DamageContact, Block: "minecraft:cactus"}, 0, "death.attack.cactus"},
		{DamageSource{Cause: DamageMagma, Block: "minecraft:magma"}, 0, "death.attack.magma"},
		{DamageSource{Cause: DamageMagma}, 0, "death.attack.generic"},
		{DamageSource{Cause: DamageNone}, 0, "death.attack.generic"},
	} {
		if got := deathMessage(c.src, c.fall); got != c.want {
			t.Errorf("%+v fell %v: %q, want %q", c.src, c.fall, got, c.want)
		}
	}
}
