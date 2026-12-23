package player

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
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
		{Name: "minecraft:clay", Count: 1, Tag: map[string]any{nbtkey.KeepOnDeath: uint8(0)}},
	}
	p.dropSlots(slots, true)
	if !slots[2].Empty() || slots[0].Empty() || len(thrown) != 0 {
		t.Fatalf("vanishing pass: %v, thrown %v", slots, thrown)
	}
	p.dropSlots(slots, false)
	if !slots[0].Empty() || slots[1].Empty() || !slices.Equal(thrown, []string{"minecraft:stone", "minecraft:clay"}) {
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
		{DamageSource{Cause: DamageEntityAttack, Attacker: &Player{}, Smash: true}, 0, "death.attack.maceSmash.player"},
	} {
		if got := deathMessage(c.src, c.fall); got != c.want {
			t.Errorf("%+v fell %v: %q, want %q", c.src, c.fall, got, c.want)
		}
	}
}

// TestDeathTextShot checks the message of a projectile's victim: its own key and the shooter's
// name, the projectile's name when nobody else shot it, and the shooter's hands otherwise.
func TestDeathTextShot(t *testing.T) {
	p := testPlayer(t)
	p.name = "Victim"
	other := &Player{name: "Shooter"}
	ghast := "%entity.ghast.name"
	for _, c := range []struct {
		src       DamageSource
		key, name string
	}{
		{DamageSource{Attacker: other, Projectile: entityname.Arrow}, "death.attack.arrow", "Shooter"},
		{DamageSource{Attacker: other, Projectile: entityname.ThrownTrident}, "death.attack.trident", "Shooter"},
		{DamageSource{Name: ghast, Projectile: entityname.Fireball}, "death.attack.mob", ghast},
		{DamageSource{Name: ghast, Projectile: entityname.SmallFireball}, "death.attack.fireball", ghast},
		{DamageSource{Projectile: entityname.Arrow}, "death.attack.mob", "%entity.arrow.name"},
		{DamageSource{Attacker: p, Projectile: entityname.Arrow}, "death.attack.mob", "%entity.arrow.name"},
	} {
		c.src.Cause = causeProjectile
		key, params := deathText(p, c.src)
		if key != c.key || !slices.Equal(params, []string{"Victim", c.name}) {
			t.Errorf("%+v: %q %q, want %q by %q", c.src, key, params, c.key, c.name)
		}
	}
}

// TestHoverName checks how a named weapon stands in a death message.
func TestHoverName(t *testing.T) {
	sword := ItemStack{Name: "minecraft:iron_sword", Count: 1}
	if got := hoverName(sword); got != "" {
		t.Errorf("no name: %q", got)
	}
	sword = sword.WithName("Biter")
	if got := hoverName(sword); got != "§o§fBiter§r" {
		t.Errorf("named: %q", got)
	}
	sword.Tag[nbtkey.Ench] = []any{map[string]any{"id": int16(9), "lvl": int16(1)}}
	if got := hoverName(sword); got != "§o§bBiter§r" {
		t.Errorf("named and enchanted: %q", got)
	}
}
