package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Bartering (piglins), matching BDS 1.26.60's barter goal: the loot of the barter table is
// thrown at the item's speed the goal picked, and the player who handed the item over gets
// the PiglinBarter event, as BDS's barter goal sends it.

// barterThrowTime is the throw time of a barter item; it has no pick-up delay.
const barterThrowTime = 5

// SpawnBarterLoot implements mob.BarterHooks. Like every mob loot roll, nothing drops
// without doMobLoot.
func (m *Mob) SpawnBarterLoot(_ *mob.Mob, table string, at, vel behavior.Vec3) {
	r := m.region()
	if r == nil || m.gone || m.s.entityLoot == nil || !m.s.mobLoot() {
		return
	}
	c := m.lootContext(r)
	pos, v := mglVec(at), mglVec(vel)
	for _, d := range m.s.entityLoot.Roll(table, c, nil) {
		for _, it := range m.s.lootStacks(d) {
			m.s.spawnItem(r.Dimension(), m.s.freshStack(it), pos, v, world.Rotation{}, 0, barterThrowTime)
		}
	}
}

// BarterDone implements mob.BarterHooks: the giver, when it is a player in the region, gets
// the PiglinBarter event with the item's ID.
func (m *Mob) BarterDone(_ *mob.Mob, giver behavior.ID, item string, targeting bool) {
	r := m.region()
	if r == nil {
		return
	}
	p := m.s.ownerPlayer(r, giver)
	if p == nil {
		return
	}
	var id int32
	if t, ok := m.s.reg.Items.ByName(item); ok {
		id = int32(t.ID)
	}
	p.send(&packet.Event{
		EntityRuntimeID: p.entity.UniqueID(),
		UsePlayerID:     true,
		Event:           &protocol.PiglinBarterEvent{ItemID: id, WasTargetingBarteringPlayer: targeting},
	})
	p.flush()
}

// handOver runs minecraft:interact's admire and barter hand-overs of the held item, before
// the interaction uses it up.
func (p *Player) handOver(o *Mob, it interaction) {
	if !it.Admire && !it.Barter {
		return
	}
	inv := &p.inventory
	held := inv.main[inv.held]
	if held.Empty() {
		return
	}
	giver := behavior.ID(p.entity.UniqueID())
	if it.Admire {
		o.m.StartAdmiring(mobItem(held), giver)
	}
	if it.Barter {
		o.m.StartBarter(giver, held.Name)
	}
}

var _ mob.BarterHooks = (*Mob)(nil)
