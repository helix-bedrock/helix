package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

const (
	// returnedFireballDamage is what a ghast takes from a fireball a player sent back at it,
	// whatever the fireball's own damage, as BDS.
	returnedFireballDamage = 1000
	// snipeDistance is how many blocks from the skeleton, eyes to feet, the player whose arrow
	// kills it must be at least for the achievement.
	snipeDistance = 50
	// striderDistance is how many blocks a strider must have carried a player through the lava of
	// the overworld for the achievement.
	striderDistance = 50
)

// striderRide is the ride through lava a strider's achievement counts.
type striderRide struct {
	// start is where the ride began.
	start mgl32.Vec3
	// rider is the unique ID of the player who rode then, who gets the achievement.
	rider behavior.ID
	// riding is if a ride is being counted, done if the strider gave its achievement: each gives
	// it once.
	riding, done bool
}

// step counts a tick of the ride: the strider is at at, ridden through lava by rider (NoID without
// a player on it or outside lava). A ride begins only in the overworld and ends when the strider
// leaves the lava or loses its rider. It reports whether the rider gets the achievement now.
func (s *striderRide) step(at mgl32.Vec3, rider behavior.ID, overworld bool) bool {
	switch {
	case s.done:
	case rider == behavior.NoID:
		s.riding = false
	case !s.riding:
		s.start, s.rider, s.riding = at, rider, overworld
	case at.Sub(s.start).Len() > striderDistance:
		s.done = true
		return true
	}
	return false
}

// tickStriderRide runs a tick of a strider's ride through lava and tells its rider when it was
// long enough.
func (m *Mob) tickStriderRide(r *world.Region) {
	rider := behavior.NoID
	if riders := m.m.Riders(); len(riders) > 0 && !m.strider.done && m.m.InLava() && m.s.ownerPlayer(r, riders[0]) != nil {
		rider = riders[0]
	}
	if m.strider.step(m.entity.Position(), rider, m.s.dimensionID(r.Dimension()) == int32(mcdb.Overworld)) {
		if p := m.s.ownerPlayer(r, m.strider.rider); p != nil {
			p.sendFact(&protocol.StriderRiddenInLavaInOverworldEvent{})
		}
	}
}

// awardLavaSwim awards the player, in lava with Fire Resistance, the achievement for it. BDS sends
// it every tick; Helix does so only while achievements can be earned, to spare the others the
// packets.
func (p *Player) awardLavaSwim() {
	if _, ok := p.Effect(EffectFireResistance); ok && p.s.achievementsOn() {
		p.awardAchievement(protocol.AchievementStayinFrosty)
	}
}

// netheriteArmour is what a player wears, head to feet, for the achievement.
var netheriteArmour = [4]string{itemname.NetheriteHelmet, itemname.NetheriteChestplate, itemname.NetheriteLeggings, itemname.NetheriteBoots}

// awardNetherite awards the player the achievement for wearing netherite armour in every slot. It
// runs each time what the player wears changes, as BDS.
func (p *Player) awardNetherite() {
	for i, want := range netheriteArmour {
		if p.inventory.armor[i].Name != want {
			return
		}
	}
	p.awardAchievement(protocol.AchievementCoverMeInDebris)
}

// awardPigFall awards every player on a pig that takes fall damage.
func (m *Mob) awardPigFall(r *world.Region) {
	for _, id := range m.m.Riders() {
		if p := m.s.ownerPlayer(r, id); p != nil {
			p.awardAchievement(protocol.AchievementWhenPigsFly)
		}
	}
}

// GiftDropped awards the player a cat brought its morning gift to.
func (m *Mob) GiftDropped(_ *mob.Mob, to behavior.ID) {
	r := m.entity.Region()
	if r == nil || m.m.Type() != entityname.Cat {
		return
	}
	if p := m.s.ownerPlayer(r, to); p != nil {
		p.awardAchievement(protocol.AchievementWhereHaveYouBeen)
	}
}

// fishBucket reports whether the item is a bucket holding a fish that counts for the achievement,
// which an axolotl or a tadpole does not.
func fishBucket(item string) bool {
	switch item {
	case itemname.CodBucket, itemname.SalmonBucket, itemname.TropicalFishBucket, itemname.PufferfishBucket:
		return true
	}
	return false
}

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

// sendFact tells the player's client that ev happened to the player; the client decides which
// achievement that is worth. Runs: the player's region.
func (p *Player) sendFact(ev protocol.Event) {
	if p.entity == nil {
		return
	}
	p.send(&packet.Event{EntityRuntimeID: p.entity.UniqueID(), UsePlayerID: true, Event: ev})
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

// iceBalled reports whether the hit that was just run on the mob is an ice ball by, in survival,
// threw killing a frostbite.
func (m *Mob) iceBalled(by *Player) bool {
	if by == nil || !m.died || m.struckBy != nameIceBall || m.m.Type() != entityname.Frostbite {
		return false
	}
	mode := by.gameMode
	if mode == GameModeDefault {
		mode = by.s.level.GameMode
	}
	return mode == GameModeSurvival
}
