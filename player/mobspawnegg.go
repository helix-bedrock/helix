package player

import (
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/protocol/packet"
)

// eggOnMob is minecraft:spawn_egg_interaction, matching BDS 1.26.60's interaction: a spawn
// egg of the clicked mob's own type, used on a mob with the component, makes a born baby
// of that type at the mob, persistent as every born actor, named with the egg's custom
// name. The player gets actor event PlayerSpawnedMob with the baby's type ID, and the
// egg is used up (not in creative). True if a baby was made.
func (p *Player) eggOnMob(o *Mob) bool {
	held := p.inventory.Held()
	typ := spawnEggMob(held.Name)
	if typ == "" || typ != o.m.Type() || o.gone || o.m.Dead() || !o.m.HasSpawnEggInteraction() {
		return false
	}
	r := o.entity.Region()
	if r == nil || !p.s.CanSpawnMob(typ) {
		return false
	}
	_, yaw, _, _ := o.m.Rotation()
	baby, ok := p.s.newMob(typ, o.entity.Position(), yaw, definition.InitBorn, "")
	if !ok {
		return false
	}
	baby.m.SetPersistent()
	if name := held.CustomName(); name != "" {
		baby.m.SetNameTag(name)
	}
	o.m.InheritAlone(baby.m)
	if !baby.spawn(r, SpawnEgg) {
		return false
	}
	if t, ok := p.s.reg.EntityTypes.ByName(typ); ok {
		p.entity.Send(actorEventData(p.runtimeID, packet.ActorEventPlayerSpawnedMob, int32(uint8(t.RuntimeID))<<16|1))
	}
	p.useUpHeld()
	p.flush()
	return true
}
