package player

import (
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
)

const (
	// returnedFireballDamage is what a ghast takes from a fireball a player sent back at it,
	// whatever the fireball's own damage, as BDS.
	returnedFireballDamage = 1000
	// snipeDistance is how many blocks from the skeleton, eyes to feet, the player whose arrow
	// kills it must be at least for the achievement.
	snipeDistance = 50
)

// achievementsOn reports whether clients are told that achievements can be earned: the world
// allows them, its cheats are off and its default game mode is not creative, as BDS.
func (s *Host) achievementsOn() bool {
	return s.level.Achievements && !s.Cheats() && s.level.GameMode != GameModeCreative
}

// awardAchievement tells the player's client that the player earned the achievement with ID id,
// one of protocol's Achievement constants. The client makes the award. As BDS, the server keeps no
// record of who earned what and tells it each time the condition is met. Runs:
// the player's region.
func (p *Player) awardAchievement(id int32) {
	if p.entity == nil {
		return
	}
	p.send(achievementPacket(p.entity.UniqueID(), id))
	p.flush()
}

// achievementPacket is the packet BDS awards achievement id with to the player with the unique ID
// player: AwardAchievement for the newest achievements, an Event for the others.
func achievementPacket(player int64, id int32) packet.Packet {
	switch id {
	case protocol.AchievementCraftersCraftingCrafters, protocol.AchievementWhoNeedsRockets, protocol.AchievementWhatGoesAroundComesAround:
		return &packet.AwardAchievement{AchievementID: id}
	}
	return &packet.Event{
		EntityRuntimeID: player,
		UsePlayerID:     true,
		Event:           &protocol.AchievementAwardedEvent{AchievementID: uint8(id)}, //nolint:gosec // the IDs fit a byte
	}
}

// fireballReturned reports whether the hit being run on the mob is a ghast's fireball that by
// sent back at a living ghast.
func (m *Mob) fireballReturned(by *Player) bool {
	return by != nil && m.struckBy == entityname.Fireball && m.m.Type() == entityname.Ghast && !m.m.Dead()
}

// sniped reports whether the hit that was just run on the mob is by's arrow killing a skeleton
// from snipeDistance or farther.
func (m *Mob) sniped(by *Player, cause DamageCause) bool {
	return by != nil && by.entity != nil && cause == causeProjectile && m.struckBy == nameArrow &&
		m.m.Type() == entityname.Skeleton && m.died &&
		by.entity.Position().Sub(m.entity.Position()).Len() >= snipeDistance
}
