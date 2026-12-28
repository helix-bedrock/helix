package player

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
)

// TestGiveAllayItem gives an allay one of a stack of diamonds, which makes the player its owner, tries to
// give it another, and takes the diamond back with an empty hand.
func TestGiveAllayItem(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.gameMode = GameModeSurvival
	o := spawnSettled(t, p, d, entityname.Allay)
	use := func(held ItemStack) {
		p.inventory.main[p.inventory.held] = held
		tx := &protocol.UseItemOnEntityTransactionData{HotBarSlot: int32(p.inventory.held)}
		if it, ok := p.s.reg.Items.ByName(held.Name); ok {
			tx.HeldItem.Stack.NetworkID = int32(it.ID)
		}
		p.interactMob(o, tx)
	}
	runIn(t, d, func(*world.Region) {
		for range 2 {
			use(ItemStack{Name: itemname.Diamond, Count: 3})
			if has := o.items.stacks[mob.EquipMainhand]; has.Name != itemname.Diamond || has.Count != 1 {
				t.Errorf("the allay holds %v", has)
			}
		}
		if n := p.inventory.Held().Count; n != 3 {
			t.Errorf("an allay with a full hand took one: %d left", n)
		}
		if o.m.Owner() != behavior.ID(p.uniqueID) || !o.m.Flag(behavior.FlagUsingItem) {
			t.Error("the allay does not follow the player who gave it an item")
		}
		use(ItemStack{})
		if !o.items.stacks[mob.EquipMainhand].Empty() || o.m.Owner() != behavior.NoID || o.m.Flag(behavior.FlagUsingItem) {
			t.Error("the allay still holds the item or follows the player")
		}
		if p.inventory.Held().Name != itemname.Diamond {
			t.Errorf("the player holds %v, not the diamond", p.inventory.Held())
		}
	})
}

// TestAllayDancesAndDoubles checks that an allay dances to a jukebox nearby and doubles once when it is
// given a shard while it dances.
func TestAllayDancesAndDoubles(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.gameMode = GameModeSurvival
	o := spawnSettled(t, p, d, entityname.Allay)
	runIn(t, d, func(r *world.Region) {
		box := &jukeboxEntity{s: p.s}
		at := world.BlockAt(o.entity.Position())
		now := uint64(r.CurrentTick()) //nolint:gosec // positive
		if o.m.Doubles(itemname.AmethystShard, now) {
			t.Error("doubles without a dance")
		}
		box.insert(r, at.Add(cube.Pos{mob.MusicReach + 2, 0, 0}), ItemStack{Name: itemname.MusicDiscCat, Count: 1})
		if o.m.Flag(protocol.EntityDataFlagDancing) {
			t.Error("dances to music too far away")
		}
		box.insert(r, at, ItemStack{Name: itemname.MusicDiscCat, Count: 1})
		if !o.m.Doubles(itemname.AmethystShard, now) {
			t.Fatal("a dancing allay does not double")
		}
		before := len(r.AppendEntitiesIn(nil, -64, -64, 64, 64))
		p.inventory.main[p.inventory.held] = ItemStack{Name: itemname.AmethystShard, Count: 2}
		p.swapHands(o, mob.Interaction{GiveItem: true})
		if n := len(r.AppendEntitiesIn(nil, -64, -64, 64, 64)); n != before+1 || p.inventory.Held().Count != 1 {
			t.Errorf("%d new allays, %d shards left", n-before, p.inventory.Held().Count)
		}
		if o.m.Doubles(itemname.AmethystShard, now) {
			t.Error("doubles again at once")
		}
		box.stopSong(r, at)
		if o.m.Flag(protocol.EntityDataFlagDancing) {
			t.Error("dances on after the music")
		}
	})
}

// TestHorseTrapSprings checks what a sprung skeleton horse trap brings.
func TestHorseTrapSprings(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	p.s.difficulty.Store(DifficultyNormal)
	o := spawnSettled(t, p, d, entityname.SkeletonHorse)
	runIn(t, d, func(*world.Region) { o.m.SpringTrap(behavior.ID(p.uniqueID)) })
	waitTicks(t, d, 2)
	runIn(t, d, func(r *world.Region) {
		horses, riders := 0, 0
		for _, e := range r.AppendEntitiesIn(nil, -64, -64, 64, 64) {
			m, ok := e.Owner().(*Mob)
			if !ok || m == o {
				continue
			}
			switch m.m.Type() {
			case entityname.SkeletonHorse:
				horses++
				if m.m.Owner() != behavior.ID(p.uniqueID) || !m.m.Persistent() || len(m.m.Riders()) != 1 {
					t.Errorf("horse of %d, stays %v, %d riders", m.m.Owner(), m.m.Persistent(), len(m.m.Riders()))
				}
			case entityname.Skeleton:
				riders++
				if head := m.items.stacks[mob.EquipHead]; head.Empty() || !m.m.Persistent() {
					t.Errorf("rider wears %v, stays %v", head, m.m.Persistent())
				}
			}
		}
		if horses != 4 || riders != 4 {
			t.Errorf("%d horses, %d riders", horses, riders)
		}
	})
}
