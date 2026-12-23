package player

import (
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/helix/world"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Cactus and sweet berry bush damage, from BDS 1.26.60. Each tick BDS's EntityInside system
// walks the blocks inside an entity's box (shrunk by 0.001, as for fire) and records the block
// that touched it; the actor's base tick then asks that block whether it hurts (a Block
// virtual) and, if so, deals 1 contact damage from it (an ActorDamageByBlockSource):
//
//   - Cactus always hurts. Its box is 1/16 inside its cell, so walking into one counts.
//   - A sweet berry bush hurts only mobs (players too) when it is past its first growth stage
//     and the mob moved more than 0.003 blocks along x or z that tick.
//
// Dropped items run the same base tick: their health is 5 and they have no hurt cooldown, so a
// cactus destroys an item in five ticks. Berry bushes leave items alone (not mobs).
// Jumping on a berry bush does nothing more in BDS; only farmland is trampled.

// DamageContact is BDS's ActorDamageCause for touching a cactus or berry bush.
const DamageContact DamageCause = mob.CauseContact

const (
	contactDamage  = 1
	berryMoveLimit = 0.003
)

// contactBlock is what a box touches that hurts by contact.
type contactBlock uint8

const (
	contactNone contactBlock = iota
	contactCactus
	contactBerry
)

// contactOf reports whether the block b hurts by contact: a cactus, or a berry bush past its
// first stage.
func (s *Host) contactOf(b uint32) contactBlock {
	switch s.reg.Blocks.Name(b) {
	case blockname.Cactus:
		return contactCactus
	case blockname.SweetBerryBush:
		if g, ok := s.reg.Blocks.States(b)[statename.Growth].(int32); ok && g > 0 {
			return contactBerry
		}
	}
	return contactNone
}

// eyeblossomPoison is how many ticks an open eyeblossom poisons a bee for.
const eyeblossomPoison = 25

// touchEyeblossom is an open eyeblossom's effect on what is in it: a bee is poisoned for a short
// while, again when that has run out, but not in a peaceful world. Measured on BDS 1.26.70.
func (m *Mob) touchEyeblossom() {
	if !m.class().eyeblossomPoisons || m.s.Difficulty() == DifficultyPeaceful {
		return
	}
	if _, has := m.m.Effects().Get(EffectPoison); !has {
		m.giveEffect(effect.Instance{ID: EffectPoison, Duration: eyeblossomPoison})
	}
}

// tickContact is a dropped item's contact damage: a cactus takes 1 from its health each tick.
func (i *ItemActor) tickContact(e *world.Entity, c burnContact) {
	if c.contact == contactCactus && !i.taken {
		i.loseHealth(e, contactDamage)
	}
}
