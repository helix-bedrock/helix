package mob

import (
	"github.com/helix-bedrock/entity/behavior"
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
