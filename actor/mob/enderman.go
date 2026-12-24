package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix/world"
)

// The enderman: BDS 1.26.60 writes it as its own class (EnderMan). On top of its
// components:
//
//   - its AI step hurts it by 1 drowning damage every tick it is in water or
//     rain, and lets go of a target a player made it angry at once that player is dead;
//   - its hurt teleports it at random 9 times in 10 when a hit would not kill it,
//     before the hit lands (even one the hurt time then ignores), and marks a player's hit;
//   - once the damage is dealt, it teleports at random again when it lived through the
//     hit.
//
// BDS also clears an enderman's jumping flag before each AI step; Helix clears every mob's
// after handing it to physics each tick, so the enderman matches without code of its own.
//
// The random teleports are minecraft:teleport's (as in BDS),
// so a riding enderman, which has no teleport component, stays.
const (
	endermanWaterHurt  = 1
	endermanHurtChance = 10
)

// endermanTick is the enderman's newServerAiStep. Runs: think.
func (m *Mob) endermanTick() {
	if m.aggroedByPlayer {
		if t := m.actor(m.target); t != nil && !t.Alive() {
			m.SetTarget(behavior.NoID)
			m.aggroedByPlayer = false
		}
	}
	if m.Wet() {
		m.do(op{kind: opHurt, n: CauseDrowning, amount: endermanWaterHurt})
	}
	if m.actor(m.target) == nil {
		m.aggroedByPlayer = false
	}
}

// endermanHurt matches BDS before the damage: a player's hit marks it, and 9 times in
// 10 a hit it would live through teleports it. Runs: whoever hurts the mob.
func (m *Mob) endermanHurt(_ int, amount float32, attacker behavior.Actor) (stop bool) {
	if attacker != nil && attacker.IsPlayer() {
		m.aggroedByPlayer = true
	}
	if m.stateEnv.World == nil || m.stateEnv.World.Random().NextInt(endermanHurtChance) == 0 {
		return false
	}
	if float32(m.Health()) > amount {
		m.randomTeleport()
	}
	return false
}

// endermanHurtEffects matches BDS after damage was dealt: it teleports when it
// lived through the hit. Runs: whoever hurts the mob.
func (m *Mob) endermanHurtEffects(dealt float32) {
	if dealt > 0 && float32(m.Health()) > dealt {
		m.randomTeleport()
	}
}

// randomTeleport is minecraft:teleport's random teleport, when the mob has the component.
func (m *Mob) randomTeleport() {
	if m.states == nil || m.states.Teleport == nil || m.stateEnv.Self == nil {
		return
	}
	m.states.Teleport.Random(&m.stateEnv, stateActions{m})
}

// projectileTeleportTries is how many random spots TeleportComponent's projectile dodge tries.
const projectileTeleportTries = 64

// DodgeProjectile is minecraft:teleport's projectile dodge, as in BDS: a mob whose minecraft:teleport has teleports_on_projectile_hit tries up to 64
// random teleports, and when one works the projectile's hit does nothing. The component's
// filter is not read (vanilla writes none). Runs: the projectile's tick, owner of the
// region.
func (m *Mob) DodgeProjectile() bool {
	if m.Dead() || m.states == nil || m.states.Teleport == nil || m.stateEnv.Self == nil {
		return false
	}
	t := m.states.Teleport
	if !t.Config().TeleportsOnProjectileHit {
		return false
	}
	for range projectileTeleportTries {
		if t.Random(&m.stateEnv, stateActions{m}) {
			return true
		}
	}
	return false
}

// BlockEnv is what an engine whose mobs carry and place blocks (take_block, place_block)
// implements on its Env.
type BlockEnv interface {
	// ItemBlock is the block an item places, with its state; ok is false for an item that
	// places none.
	ItemBlock(it behavior.Item) (b behavior.PlacedBlock, ok bool)
	// BlockItem is one of the block as an item, its state kept.
	BlockItem(b behavior.Block) behavior.Item
	// MayPlace is the block's mayPlace at p.
	MayPlace(r *world.Region, p behavior.Pos, block string) bool
}

// BlockItem implements behavior.BlockCarrier: one of the block, ItemStack(block, 1), its
// state kept as BDS's take_block keeps it.
func (m *Mob) BlockItem(b behavior.Block) behavior.Item {
	if e, ok := m.rt.Env.(BlockEnv); ok {
		return e.BlockItem(b)
	}
	return behavior.Item{Name: b.Name, Count: 1}
}

// CarriedBlock implements behavior.BlockCarrier: the block the main hand item places.
func (m *Mob) CarriedBlock() (behavior.PlacedBlock, bool) {
	e, ok := m.rt.Env.(BlockEnv)
	it := m.Slot(behavior.SlotMainhand)
	if !ok || it.Empty() {
		return behavior.PlacedBlock{}, false
	}
	return e.ItemBlock(it)
}

// MayPlace implements behavior.BlockCarrier.
func (m *Mob) MayPlace(block string, p behavior.Pos) bool {
	e, ok := m.rt.Env.(BlockEnv)
	return ok && m.v.r != nil && e.MayPlace(m.v.r, p, block)
}

// CanSeeBlock implements behavior.BlockCarrier: the line from the mob's attach
// point 3 to the block's centre hits nothing, or hits that block.
func (m *Mob) CanSeeBlock(p behavior.Pos) bool {
	if m.v.r == nil {
		return false
	}
	from := m.AttachPos(attachHead)
	to := path.Vec3{X: float32(p.X) + 0.5, Y: float32(p.Y) + 0.5, Z: float32(p.Z) + 0.5}
	hit, ok := m.v.clip(from, to)
	return !ok || floor32(hit.X) == p.X && floor32(hit.Y) == p.Y && floor32(hit.Z) == p.Z
}
