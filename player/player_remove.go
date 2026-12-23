package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
)

// Removing entities (/remove): an entity is taken out of the world the way the engine takes
// it out when it despawns or falls out of the world, each kind by its own removal, never by
// hurting it: no death, no drops, no experience, no loot, no death or kill events and no
// death message; EntityRemoveEvent fires with RemoveCommand. The world then removes it on its region's next tick, which tells every
// viewer and drops it from the region's lists, and a removed entity is not saved again.

// RemoveEntity takes the target out of the world as a despawn does (see above). Everything
// tied to it is let go first: riders get off, it gets off what it rides, it lets go of its own
// leash and the mobs it holds by a leash are let go, all without a lead item dropping; a
// container it carries (a chest boat or minecart) closes for its viewers and its items go with
// it. Players are never removed: false for one, and for an entity already gone. Runs: the
// player's region; an entity of another one goes at its next tick.
func (p *Player) RemoveEntity(t command.Target) bool {
	et, ok := t.(EntityTarget)
	if ok && et.seen != nil {
		et.doom()
		RunOnTarget(et, func(t command.Target) { p.s.takeOut(t.(EntityTarget).e, RemoveCommand) })
		return true
	}
	return ok && et.e != nil && p.s.takeOut(et.e, RemoveCommand)
}

// takeOut is RemoveEntity for any reason. Runs: the entity's region.
func (h *Host) takeOut(e *world.Entity, why RemoveReason) bool {
	r := e.Region()
	if r == nil {
		return false
	}
	switch o := e.Owner().(type) {
	case *Player:
		return false
	case *Mob:
		if o.gone {
			return false
		}
		if o.m.LeashHolder() != behavior.NoID {
			o.m.Unleash(false)
		}
		o.remove(e)
	case *ItemActor:
		if o.taken {
			return false
		}
		o.Remove()
	case *Projectile:
		if o.gone {
			return false
		}
		o.remove(e)
	case *Boat:
		if o.gone {
			return false
		}
		o.remove(r)
	case *Minecart:
		if o.gone {
			return false
		}
		o.remove(r)
	case *FallingBlock:
		if o.gone {
			return false
		}
		o.remove(e)
	case *FishingHook:
		if o.gone {
			return false
		}
		o.remove()
	case *AreaEffectCloud:
		if o.gone {
			return false
		}
		o.remove()
	case *XPOrb:
		if o.taken {
			return false
		}
		o.remove(e)
	case *Cushion:
		if o.gone {
			return false
		}
		o.Break(r, false)
	case *LeashKnot:
		if o.gone {
			return false
		}
		// Quietly, unlike Break: its mobs are let go below with no lead dropped.
		o.gone = true
		e.Remove()
	case *PrimedTNT:
		if o.gone {
			return false
		}
		o.gone = true
		e.Remove()
	case *EndCrystal:
		if o.gone {
			return false
		}
		o.gone = true
		e.Remove()
	case *FireworkRocket:
		if o.gone {
			return false
		}
		o.gone = true
		e.Remove()
	case *EnderEye:
		if o.gone {
			return false
		}
		o.gone = true
		e.Remove()
	default:
		// Evoker fangs, lightning and other kinds with no state to let go.
		e.Remove()
	}
	h.entityRemoved(e, why)
	for _, m := range h.leashedTo(r, behavior.ID(e.UniqueID())) {
		m.m.Unleash(false)
	}
	for _, b := range h.boatsLeashedTo(r, behavior.ID(e.UniqueID())) {
		b.unleash(r, false)
	}
	return true
}

// LookedAtTarget is what the player's look meets first within reach blocks, in front of any
// block that blocks the look (lookAt): a *Player for a player, else an EntityTarget; false
// when the look meets a block or nothing first. Runs: the player's region.
func (p *Player) LookedAtTarget(reach float32) (command.Target, bool) {
	if p.entity == nil {
		return nil, false
	}
	r := p.entity.Region()
	if r == nil {
		return nil, false
	}
	hit, _ := p.lookAt(r, reach, nil)
	if hit.entity == nil {
		return nil, false
	}
	if o, ok := hit.entity.Owner().(*Player); ok {
		return o, true
	}
	return EntityTarget{e: hit.entity}, true
}
