package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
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
	// starExplosion is the FireworkType of a star shaped explosion.
	starExplosion = 2
	// crafterReach is how many blocks from the middle of a crafter's block, on each axis, a box
	// reaches in which players see it craft a crafter.
	crafterReach = 8.5
)

// shootingStarReach is how far from an exploding rocket on each axis players get the achievement
// for it.
var shootingStarReach = mgl32.Vec3{50.5, 50.5, 51.75}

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
	return s.keepsAchievements() && !s.Cheats() && s.level.GameMode != GameModeCreative
}

// keepsAchievements reports whether the world has not lost its achievements.
func (s *Host) keepsAchievements() bool { return s.level.Achievements && !s.achievementsLost.Load() }

// AchievementsLost reports whether the world lost its achievements for good since it was opened,
// which its level.dat then keeps. Runs: anywhere.
func (s *Host) AchievementsLost() bool { return s.achievementsLost.Load() }

// loseAchievements takes the world's achievements for good, as BDS does when somebody makes a
// player, or all new players, operator in the permission screen; /op, permissions.json and
// joining as one do not. There is no way back. With the achievements setting off the world is
// left as it is. by is who asked. Runs: anywhere.
func (s *Host) loseAchievements(by *Player) {
	if s.level.Achievements && s.achievementsLost.CompareAndSwap(false, true) {
		s.log.Warn("This world gives no achievements any more: an operator was made in the permission screen", "by", by.name)
	}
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

// skeletonKind reports whether the mob type is one of the skeletons that count for a snipe: every
// one of them does, not the plain one only.
func skeletonKind(typ string) bool {
	switch typ {
	case entityname.Skeleton, entityname.Stray, entityname.WitherSkeleton, entityname.Bogged, entityname.Parched:
		return true
	}
	return false
}

// sniped reports whether the hit that was just run on the mob is by's arrow killing a skeleton
// from snipeDistance or farther.
func (m *Mob) sniped(r *world.Region, by *Player, cause DamageCause) bool {
	if by == nil || by.entity == nil {
		return false
	}
	feet, _ := by.placeFrom(r)
	return cause == causeProjectile && m.struckBy == nameArrow &&
		skeletonKind(m.m.Type()) && m.died &&
		feet.Add(mgl32.Vec3{0, posHeight, 0}).Sub(m.entity.Position()).Len() >= snipeDistance
}

// iceBalled reports whether the hit that was just run on the mob is an ice ball by, in survival,
// threw killing a frostbite.
func (m *Mob) iceBalled(r *world.Region, by *Player) bool {
	if by == nil || !m.died || m.struckBy != nameIceBall || m.m.Type() != entityname.Frostbite {
		return false
	}
	return by.modeFrom(r) == GameModeSurvival
}

// froglightNames is the three froglights the achievement wants.
var froglightNames = [...]string{blockname.OchreFroglight, blockname.VerdantFroglight, blockname.PearlescentFroglight}

// froglightCounts is how many of each of froglightNames an inventory holds.
type froglightCounts [len(froglightNames)]int32

// countFroglights counts the froglights in the inventory's main slots.
func (inv *playerItems) countFroglights() (n froglightCounts) {
	for i := range inv.main {
		if inv.main[i].Empty() {
			continue
		}
		for k, name := range froglightNames {
			if inv.main[i].Name == name {
				n[k] += int32(inv.main[i].Count)
			}
		}
	}
	return n
}

// awardFroglights awards the player, unless in creative, the achievement for holding all three
// froglights, each time it gets one more of any of them. It runs after what the player holds
// changed.
func (p *Player) awardFroglights() {
	now, was := p.inventory.countFroglights(), p.froglights
	p.froglights = now
	if now[0] > was[0] || now[1] > was[1] || now[2] > was[2] {
		if now[0] > 0 && now[1] > 0 && now[2] > 0 && !p.creative() {
			p.awardAchievement(protocol.AchievementWithOurPowersCombined)
		}
	}
}

// awardTNTCube awards a survival player the achievement for giving a sulfur cube TNT.
func (p *Player) awardTNTCube(o *Mob, given ItemStack) {
	if given.Name == blockname.Tnt && o.m.Type() == entityname.SulfurCube && p.GameMode() == GameModeSurvival {
		p.awardAchievement(protocol.AchievementUhOh)
	}
}

// helpKiller gives the player or mob with the ID by, which just killed the mob, the regeneration
// of the axolotls that were after it, and awards a player the achievement for that help.
func (m *Mob) helpKiller(r *world.Region, by behavior.ID) {
	if by == behavior.NoID {
		return
	}
	p := m.s.ownerPlayer(r, by)
	var killer behavior.Actor
	if p != nil {
		killer = actorOf(p.entity)
	} else if k := m.s.Mob(r, by); k != nil {
		killer = k
	}
	if killer == nil {
		return
	}
	for n := m.m.HelpKiller(r, killer); p != nil && n > 0; n-- {
		p.awardAchievement(protocol.AchievementFriend)
	}
}

// awardCrafter awards every player whose body touches the box around the crafter at pos, which
// just threw out a crafter it made. Players in creative get nothing. Runs: owner of the region.
func awardCrafter(r *world.Region, pos cube.Pos) {
	mid := blockCenter(pos)
	reach := mgl32.Vec3{crafterReach, crafterReach, crafterReach}
	lo, hi := mid.Sub(reach), mid.Add(reach)
	for _, e := range r.AppendPlayers(nil) {
		p, ok := e.Owner().(*Player)
		if !ok || p.mode() == GameModeCreative {
			continue
		}
		if at, top, ok := p.BlastBox(); ok && at[0] <= hi[0] && lo[0] <= top[0] && at[1] <= hi[1] && lo[1] <= top[1] && at[2] <= hi[2] && lo[2] <= top[2] {
			p.awardAchievement(protocol.AchievementCraftersCraftingCrafters)
		}
	}
}

// shootingStar reports whether the rocket item has an explosion that counts for the achievement:
// a star with a trail and a twinkle.
func shootingStar(item ItemStack) bool {
	star := func(m map[string]any) bool {
		return nbtInt(m["FireworkType"]) == starExplosion && nbtInt(m["FireworkTrail"]) != 0 && nbtInt(m["FireworkFlicker"]) != 0
	}
	switch l := fireworksTag(item)["Explosions"].(type) {
	case []any:
		for _, v := range l {
			if m, ok := v.(map[string]any); ok && star(m) {
				return true
			}
		}
	case []map[string]any:
		return slices.ContainsFunc(l, star)
	}
	return false
}

// awardSpread awards the player who gets credit for the mob's death, whose experience a sculk
// catalyst took. Runs: owner of the region.
func (m *Mob) awardSpread(r *world.Region) {
	if !m.m.LastHitByPlayer() {
		return
	}
	if p := m.s.ownerPlayer(r, m.m.LastHurtByPlayer()); p != nil {
		p.awardAchievement(protocol.AchievementItSpreads)
	}
}

// fashionShow reports whether changing the armour stand's pose counts for the achievement: the
// stand wears something in all four armour slots and the player holds an item that is held like a
// tool or weapon.
func (p *Player) fashionShow(o *Mob) bool {
	for i := range len(netheriteArmour) {
		if o.items.stacks[standSlot(standSlotArmour+i)].Empty() {
			return false
		}
	}
	held := p.Held()
	return !held.Empty() && p.s.game != nil && p.s.game.handEquipped[held.Name]
}
