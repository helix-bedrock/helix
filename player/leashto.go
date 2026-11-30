package player

import (
	"github.com/helix-bedrock/entity/behavior"
)

// Leashes handed to and taken from an entity with minecraft:leashable_to (a boat, a happy
// ghast), matching BDS 1.26.60. A player leading mobs who interacts with it ties every
// leashed mob that is close enough to it, unless the only mob led is that entity itself;
// with can_retrieve_from, a player leading nothing takes back the leashes it holds. A mob
// moves only while the new holder is within its leash preset's maximum distance (box
// centre to box centre), and the lead sound plays at the entity once any moved.

// soundLeash is the lead's level sound.
const soundLeash = 557

// leashToMob is the leashable_to interaction; false when it did nothing.
func (p *Player) leashToMob(o *Mob) bool {
	cfg, ok := o.m.LeashableTo()
	r := p.entity.Region()
	if !ok || r == nil {
		return false
	}
	self, target := behavior.ID(p.uniqueID), behavior.ID(o.entity.UniqueID())
	led := p.s.leashedTo(r, self)
	if len(led) > 0 && !(len(led) == 1 && led[0] == o) {
		return p.moveLeashes(led, o, actorOf(o.entity), target)
	}
	if cfg.CanRetrieveFrom {
		if held := p.s.leashedTo(r, target); len(held) > 0 {
			return p.moveLeashes(held, o, actorOf(p.entity), self)
		}
	}
	return false
}

// moveLeashes ties each of the mobs that can reach the new holder to it, then plays the lead
// sound at the leashable_to entity o.
func (p *Player) moveLeashes(mobs []*Mob, o *Mob, holder behavior.Actor, id behavior.ID) bool {
	moved := false
	hc := boxCentre(holder.Box())
	for _, m := range mobs {
		if m == o || !m.m.Leashable() {
			continue
		}
		reach := m.m.LeashMaxDistance(holder)
		mc := boxCentre(actorOf(m.entity).Box())
		dx, dy, dz := hc.X-mc.X, hc.Y-mc.Y, hc.Z-mc.Z
		if dx*dx+dy*dy+dz*dz > reach*reach {
			continue
		}
		m.m.SetLeashHolder(id)
		moved = true
	}
	if moved {
		o.Sound(o.m, soundLeash, boxCentre(actorOf(o.entity).Box()))
	}
	return moved
}

// boxCentre is the middle of a box.
func boxCentre(b behavior.Box) behavior.Vec3 {
	return behavior.Vec3{X: (b.Min.X + b.Max.X) / 2, Y: (b.Min.Y + b.Max.Y) / 2, Z: (b.Min.Z + b.Max.Z) / 2}
}
