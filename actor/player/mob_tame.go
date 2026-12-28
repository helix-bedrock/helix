package player

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// The taming, trusting, tame-mount and sitting parts of a player's use on a mob
// (mobInteractions has their order). The mob decides (actor/mob/tame.go); the engine does the
// item work.

// tameMob is minecraft:tameable: a tame item is used up (or becomes its result) whether the
// try succeeds or not.
func (p *Player) tameMob(o *Mob) bool {
	held := p.inventory.Held()
	if held.Empty() {
		return false
	}
	result, ok := o.m.Tame(actorOf(p.entity), mob.HeldItem{Name: held.Name})
	if !ok {
		return false
	}
	p.showFeed(o, held)
	p.useFed(result)
	return true
}

// trustMob is minecraft:trusting: the mob shows eating the item, the item is
// used up, then the mob rolls.
func (p *Player) trustMob(o *Mob) bool {
	held := p.inventory.Held()
	if held.Empty() || !o.m.FeedTrust(mob.HeldItem{Name: held.Name}) {
		return false
	}
	p.showFeed(o, held)
	p.useUpHeld()
	p.flush()
	return true
}

// bribeMob is minecraft:bribeable: as BDS, it uses up the item, the mob
// shows eating it and is bribed (callback).
func (p *Player) bribeMob(o *Mob) bool {
	held := p.inventory.Held()
	bribed := o.m.Flag(behavior.FlagTreasure)
	if held.Empty() || !o.m.Bribe(mob.HeldItem{Name: held.Name}) {
		return false
	}
	p.useUpHeld()
	p.showFeed(o, held)
	if !bribed {
		p.awardAchievement(protocol.AchievementEcholocation)
	}
	p.flush()
	return true
}

// giveMob is minecraft:giveable: one of the held item goes into the mob's inventory and the
// player's is used up (callback).
func (p *Player) giveMob(o *Mob) bool {
	held := p.inventory.Held()
	if held.Empty() || !o.m.Give(actorOf(p.entity), held.Name) {
		return false
	}
	p.useUpHeld()
	p.flush()
	return true
}

// showFeed matches BDS: ActorEvent 57 with the item's ID and aux for those
// who see the mob, and the eat game event at its mouth (the eyes stand in: mobs have no
// attach points yet).
func (p *Player) showFeed(o *Mob, held ItemStack) {
	if t, ok := p.s.reg.Items.ByName(held.Name); ok {
		o.entity.Send(actorEventData(o.m.RuntimeID(), packet.ActorEventFeed, int32(t.ID)<<16|int32(uint16(held.Meta))))
	}
	o.m.EatGameEvent(o.m.Eyes())
}

// feedMount is minecraft:tamemount's feeding: a feed item raises the mount's temper and is
// used up; an auto-reject item (a saddle on a wild horse) makes the mount rear up and is
// kept, and the player's arm swings, sent to the player too (a packet capture of BDS 1.26.60:
// Animate with the interact swing source, then the horse's mad sound and flags).
func (p *Player) feedMount(o *Mob) bool {
	held := p.inventory.Held()
	if held.Empty() {
		return false
	}
	r, ok := o.m.FeedMount(mob.HeldItem{Name: held.Name})
	if !ok {
		return false
	}
	switch r {
	case state.InteractFeed:
		p.showFeed(o, held)
		p.useUpHeld()
		p.flush()
	case state.InteractReject:
		if reg := p.entity.Region(); reg != nil {
			reg.Broadcast(p.eyeBlock(), &packet.Animate{
				ActionType: packet.AnimateActionSwingArm, EntityRuntimeID: p.runtimeID, SwingSource: packet.AnimateSwingSourceInteract,
			}, nil)
		}
	}
	return true
}

// sitMob is minecraft:sittable: the owner makes the mob sit or stand.
func (p *Player) sitMob(o *Mob) bool {
	if !o.m.ToggleSit(actorOf(p.entity)) {
		return false
	}
	o.m.InteractVibration("")
	return true
}

var _ mob.TreasureEnv = (*Host)(nil)

// treasureHeight is the height a dolphin swims to on its way to a structure. BDS's search does not
// know how high a structure lies and gives every one of them this height.
const treasureHeight = 64

// SeekStructures implements mob.TreasureEnv: as /locate finds them, off the tick, since the search
// generates terrain.
func (s *Host) SeekStructures(d *world.Dimension, kinds []string, from behavior.Pos, found func(at []behavior.Pos)) {
	known := d.Structures()
	kinds = slices.DeleteFunc(slices.Clone(kinds), func(k string) bool { return !slices.Contains(known, k) })
	if len(kinds) == 0 {
		found(nil)
		return
	}
	s.wg.Go(func() {
		var at []behavior.Pos
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("treasure search", "structures", kinds, "panic", r)
			}
			found(at)
		}()
		for _, k := range kinds {
			if l, ok := d.LocateStructure(k, from.X, from.Z, nil); ok {
				at = append(at, behavior.Pos{X: int32(l.Pos[0]), Y: treasureHeight, Z: int32(l.Pos[2])}) //nolint:gosec // block coordinates fit
			}
		}
	})
}

// LootChest implements mob.TreasureEnv.
func (s *Host) LootChest(r *world.Region, b behavior.Box) (at behavior.Pos, ok bool) {
	lo := cube.Pos{int(floorInt(b.Min.X)), int(floorInt(b.Min.Y)), int(floorInt(b.Min.Z))}
	hi := cube.Pos{int(floorInt(b.Max.X)), int(floorInt(b.Max.Y)), int(floorInt(b.Max.Z))}
	r.BlockEntitiesIn(lo, hi, func(pos cube.Pos, e world.BlockEntity) {
		if c, chest := e.(*Chest); chest && !ok && hasLootTable(c.saved) {
			at, ok = goalPos(pos), true
		}
	})
	return at, ok
}
