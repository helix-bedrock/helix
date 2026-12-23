package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/protocol"

	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
)

// TestMilkMooshroom checks that a bowl used on a mooshroom becomes its stew: a mushroom stew,
// or the suspicious stew of the flower a brown one was fed, which is used up with it.
func TestMilkMooshroom(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	p.s.entityLoot = tables
	p.gameMode = GameModeSurvival
	freeze(d)
	var o *Mob
	onRegion(d, func(*world.Region) {
		o, _ = p.s.SpawnMobEvent(d, entityname.Mooshroom, p.entity.Position().Add(mgl32.Vec3{1, 0, 0}), 0, "minecraft:ageable_grow_up")
	})
	if o == nil {
		t.Fatal("no mooshroom")
	}
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 2 })
	bowl, _ := p.s.reg.Items.ByName(itemname.Bowl)
	milk := func() (got ItemStack) {
		tx := &protocol.UseItemOnEntityTransactionData{HotBarSlot: int32(p.inventory.held)}
		tx.HeldItem.Stack.NetworkID = int32(bowl.ID)
		runIn(t, d, func(*world.Region) {
			p.inventory.main = [len(p.inventory.main)]ItemStack{}
			p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.Bowl, Count: 1}
			p.interactMob(o, tx)
			for _, s := range p.inventory.main {
				if !s.Empty() {
					got = s
					return
				}
			}
		})
		waitTicks(t, d, 1) // what an event changes in the mob comes with its next tick
		return got
	}
	if s := milk(); s.Name != itemname.MushroomStew {
		t.Errorf("no flower: %+v", s)
	}
	runIn(t, d, func(*world.Region) { o.m.Event("minecraft:ate_allium", 0) })
	waitTicks(t, d, 1)
	if s := milk(); s.Name != itemname.SuspiciousStew || s.Meta != 7 {
		t.Errorf("fed an allium: %+v", s)
	}
	if s := milk(); s.Name != itemname.MushroomStew {
		t.Errorf("the flower is used up: %+v", s)
	}
}
