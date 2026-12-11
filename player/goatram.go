package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// DropHorn implements mob.HornHooks, as BDS 1.26.60: the horn drops at p, and the break
// sounds at the goat. doMobLoot does not matter here.
func (m *Mob) DropHorn(_ *mob.Mob, p behavior.Vec3) {
	r := m.region()
	if r == nil || m.gone {
		return
	}
	aux, ok := m.m.BreakHorn()
	if !ok {
		return
	}
	m.s.spawnMobDrop(r, ItemStack{Name: itemname.GoatHorn, Meta: int16(aux), Count: 1}, mglVec(p)) //nolint:gosec // below 8
	pos := m.entity.Position()
	playSound(r, world.BlockAt(pos), soundEvent{name: packet.SoundEventHornBreak, pos: pos, extra: -1}, nil)
}

var _ mob.HornHooks = (*Mob)(nil)
