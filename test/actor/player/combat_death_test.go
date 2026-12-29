package player_test

import (
	"slices"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
)

// TestDeathDrops checks what a death takes from every place a player keeps items, as on BDS 1.26.70:
// vanishing items go without a drop, items kept on death stay, vanishing or not, the held item
// falls from the hand and the rest is thrown any way.
func TestDeathDrops(t *testing.T) {
	t.Parallel()
	var thrown []string
	ways := map[string]player.DropWay{}
	w := playertest.Open(t, player.Start{Register: func(s *player.Setup) {
		s.Systems().DropItem = func(_ *player.Player, s player.ItemStack, way player.DropWay) bool {
			thrown = append(thrown, s.Name)
			ways[s.Name] = way
			return true
		}
	}})
	*w.In.Flush = func() {}
	vanishing := enchantmentWith(t, w, func(e *player.Enchantment) bool { return e.VanishesOnDeath })
	item := func(name string) player.ItemStack { return player.ItemStack{Name: name, Count: 1} }
	gone := func(name string) player.ItemStack { return item(name).WithEnchant(vanishing, 1) }
	p := w.Player
	armour, offhand, cursor, main := p.Armour(), p.Offhand(), p.UI(), p.Inventory()
	places := []*player.Inventory{armour, offhand, cursor, main}
	w.Run(func(*world.Region) {
		main.Clear()
		for slot, it := range []player.ItemStack{gone(itemname.IronHelmet), item(itemname.IronChestplate), item(itemname.IronLeggings).WithKeepOnDeath(true)} {
			armour.SetItem(slot, it)
		}
		offhand.SetItem(0, gone(itemname.Shield))
		cursor.SetItem(0, gone(itemname.Bow))
		main.SetItem(0, item(itemname.Apple))
		main.SetItem(1, item(itemname.Diamond))
		main.SetItem(2, gone(itemname.IronSword))
		main.SetItem(20, gone(itemname.IronHoe).WithKeepOnDeath(true))
		w.In.DropAll()
	})
	if want := []string{itemname.IronChestplate, itemname.Apple, itemname.Diamond}; !slices.Equal(thrown, want) {
		t.Errorf("thrown %v, want %v", thrown, want)
	}
	if p.HeldSlot() != 0 {
		t.Fatalf("held slot %d, want 0", p.HeldSlot())
	}
	for name, way := range ways {
		want := player.DropAnyWay
		if name == itemname.Apple {
			want = player.DropFromHand
		}
		if way != want {
			t.Errorf("%s dropped the way %d, want %d", name, way, want)
		}
	}
	var left []string
	w.Run(func(*world.Region) {
		for _, place := range places {
			for _, it := range place.Items() {
				if !it.Empty() {
					left = append(left, it.Name)
				}
			}
		}
	})
	if want := []string{itemname.IronLeggings, itemname.IronHoe}; !slices.Equal(left, want) {
		t.Errorf("left %v, want %v", left, want)
	}
}

// enchantmentWith is the ID of the enchantment of the world's that is so.
func enchantmentWith(t *testing.T, w *playertest.World, is func(e *player.Enchantment) bool) int16 {
	t.Helper()
	all := w.Host.Enchantments()
	i := slices.IndexFunc(all, func(e player.Enchantment) bool { return is(&e) })
	if i < 0 {
		t.Fatal("no such enchantment")
	}
	return all[i].ID
}

// TestDeathMessage checks the message of each cause.
func TestDeathMessage(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	for _, c := range []struct {
		src  player.DamageSource
		fall float32
		want string
	}{
		{player.DamageSource{Cause: player.DamageFall}, 5, "death.attack.fall"},
		{player.DamageSource{Cause: player.DamageFall}, 5.1, "death.fell.accident.generic"},
		{player.DamageSource{Cause: player.DamageDrowning}, 0, "death.attack.drown"},
		{player.DamageSource{Cause: player.DamageVoid}, 40, "death.attack.outOfWorld"},
		{player.DamageSource{Cause: player.DamageBlockExplosion}, 0, "death.attack.explosion.by.bed"},
		{player.DamageSource{Cause: player.DamageEntityExplosion}, 0, "death.attack.explosion"},
		{player.DamageSource{Cause: player.DamageEntityExplosion, Name: "%entity.creeper.name"}, 0, "death.attack.explosion.player"},
		{player.DamageSource{Cause: player.DamageContact, Block: blockname.Cactus}, 0, "death.attack.cactus"},
		{player.DamageSource{Cause: player.DamageMagma, Block: blockname.Magma}, 0, "death.attack.magma"},
		{player.DamageSource{Cause: player.DamageMagma}, 0, "death.attack.generic"},
		{player.DamageSource{Cause: player.DamageNone}, 0, "death.attack.generic"},
		{player.DamageSource{Cause: player.DamageEntityAttack, Attacker: &player.Player{}, Smash: true}, 0, "death.attack.maceSmash.player"},
	} {
		p.SetFallDistance(c.fall)
		if got, _ := w.In.DeathText(c.src); got != c.want {
			t.Errorf("%+v fell %v: %q, want %q", c.src, c.fall, got, c.want)
		}
	}
}

// TestDeathTextShot checks the message of a projectile's victim: its own key and the shooter's
// name, the projectile's name when nobody else shot it, and the shooter's hands otherwise.
func TestDeathTextShot(t *testing.T) {
	t.Parallel()
	w := playertest.Open(t, player.Start{})
	p := w.Player
	other, in := w.Guest(t)
	*w.In.Name, *in.Name = "Victim", "Shooter"
	ghast := "%entity.ghast.name"
	for _, c := range []struct {
		src       player.DamageSource
		key, name string
	}{
		{player.DamageSource{Attacker: other, Projectile: entityname.Arrow}, "death.attack.arrow", "Shooter"},
		{player.DamageSource{Attacker: other, Projectile: entityname.ThrownTrident}, "death.attack.trident", "Shooter"},
		{player.DamageSource{Name: ghast, Projectile: entityname.Fireball}, "death.attack.mob", ghast},
		{player.DamageSource{Name: ghast, Projectile: entityname.SmallFireball}, "death.attack.fireball", ghast},
		{player.DamageSource{Projectile: entityname.Arrow}, "death.attack.mob", "%entity.arrow.name"},
		{player.DamageSource{Attacker: p, Projectile: entityname.Arrow}, "death.attack.mob", "%entity.arrow.name"},
	} {
		c.src.Cause = player.DamageProjectile
		key, params := w.In.DeathText(c.src)
		if key != c.key || !slices.Equal(params, []string{"Victim", c.name}) {
			t.Errorf("%+v: %q %q, want %q by %q", c.src, key, params, c.key, c.name)
		}
	}
}

// TestHoverName checks how a named weapon stands in a death message.
func TestHoverName(t *testing.T) {
	t.Parallel()
	_, host := playertest.OpenHost(t, nil)
	sword := player.ItemStack{Name: itemname.IronSword, Count: 1}
	if got := host.HoverName(sword); got != "" {
		t.Errorf("no name: %q", got)
	}
	sword = sword.WithName("Biter")
	if got := host.HoverName(sword); got != "§o§fBiter§r" {
		t.Errorf("named: %q", got)
	}
	sword = sword.WithEnchant(player.EnchantSharpness, 1)
	if got := host.HoverName(sword); got != "§o§bBiter§r" {
		t.Errorf("named and enchanted: %q", got)
	}
}
