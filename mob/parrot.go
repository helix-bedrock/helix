package mob

import (
	"github.com/helix-bedrock/entity/behavior"
)

// The parrot's own rules, as BDS 1.26.60's Parrot class: it imitates monsters, dances to a
// jukebox, sits down only on the ground, is not pulled into a vehicle while it sits, and
// takes no damage but the void's while it rides (a player's shoulder).

// typeParrot is the parrot's identifier.
const typeParrot = "minecraft:parrot"

// flagDancing is the actor flag of a dancing mob.
const flagDancing = 51

// damageVoid is the void's damage cause, the only one that hurts a riding parrot.
const damageVoid = 12

// The imitation numbers.
const (
	// imitateNearbyOdds is the one in how many ambient sounds a parrot tries to imitate a
	// monster near it.
	imitateNearbyOdds = 800
	// imitateRandomOdds is the one in how many ambient sounds it imitates any monster.
	imitateRandomOdds = 1000
	// imitateReach is how far past its box it looks for a monster.
	imitateReach = 20
	// danceReach is how far from a jukebox a parrot dances, and how far it may go before it
	// stops.
	danceReach = 10
)

// parrotImitations are the sounds a parrot imitates each mob with, in the order BDS keeps
// them, which its random imitation draws from.
var parrotImitations = []struct {
	typ   string
	sound int
}{
	{"minecraft:camel_husk", 575}, {"minecraft:parched", 574}, {"minecraft:zombie_villager", 172},
	{"minecraft:zombie", 170}, {"minecraft:wolf", 169}, {"minecraft:wither_skeleton", 168},
	{"minecraft:witch", 166}, {"minecraft:spider", 162}, {"minecraft:warden", 426},
	{"minecraft:slime", 161}, {"minecraft:vex", 164}, {"minecraft:skeleton", 160},
	{"minecraft:silverfish", 159}, {"minecraft:polar_bear", 157}, {"minecraft:magma_cube", 156},
	{"minecraft:ravager", 549}, {"minecraft:shulker", 158}, {"minecraft:zombie_pigman", 171},
	{"minecraft:husk", 154}, {"minecraft:guardian", 548}, {"minecraft:ghast", 153},
	{"minecraft:vindicator", 165}, {"minecraft:evocation_illager", 152}, {"minecraft:enderman", 150},
	{"minecraft:happy_ghast", 553}, {"minecraft:creeper", 147}, {"minecraft:pillager", 550},
	{"minecraft:endermite", 151}, {"minecraft:wither", 167}, {"minecraft:stray", 163},
	{"minecraft:drowned", 531}, {"minecraft:cave_spider", 146}, {"minecraft:ender_dragon", 149},
	{"minecraft:zoglin", 547}, {"minecraft:elder_guardian", 148}, {"minecraft:blaze", 145},
	{"minecraft:breeze", 494}, {"minecraft:creaking", 532}, {"minecraft:zombie_villager_v2", 172},
	{"minecraft:phantom", 546}, {"minecraft:bogged", 510},
}

// monsterTypes are the types BDS counts as monsters, which a parrot looks among for one to
// imitate.
var monsterTypes = map[string]bool{
	"minecraft:zombie": true, "minecraft:creeper": true, "minecraft:skeleton": true,
	"minecraft:spider": true, "minecraft:zombie_pigman": true, "minecraft:slime": true,
	"minecraft:enderman": true, "minecraft:silverfish": true, "minecraft:cave_spider": true,
	"minecraft:ghast": true, "minecraft:magma_cube": true, "minecraft:blaze": true,
	"minecraft:zombie_villager": true, "minecraft:witch": true, "minecraft:stray": true,
	"minecraft:husk": true, "minecraft:wither_skeleton": true, "minecraft:guardian": true,
	"minecraft:elder_guardian": true, "minecraft:wither": true, "minecraft:ender_dragon": true,
	"minecraft:shulker": true, "minecraft:endermite": true, "minecraft:vindicator": true,
	"minecraft:phantom": true, "minecraft:ravager": true, "minecraft:evocation_illager": true,
	"minecraft:vex": true, "minecraft:drowned": true, "minecraft:pillager": true,
	"minecraft:zombie_villager_v2": true, "minecraft:elder_guardian_ghost": true,
	"minecraft:zoglin": true, "minecraft:warden": true, "minecraft:breeze": true,
	"minecraft:bogged": true, "minecraft:creaking": true, "minecraft:parched": true,
}

// imitation is the sound a parrot imitates the type with, false for none.
func imitation(typ string) (int, bool) {
	for _, im := range parrotImitations {
		if im.typ == typ {
			return im.sound, true
		}
	}
	return 0, false
}

// dancing is a parrot's jukebox: where it plays and which song, while active.
type dancing struct {
	at     behavior.Vec3
	source uint64
	active bool
	has    bool
}

// isParrot reports that the mob is a parrot, which has the Parrot class's rules.
func (m *Mob) isParrot() bool { return m.typ == typeParrot }

// parrotAmbient is the parrot's ambient sound: none while silent, else a nearby monster
// imitated now and then, else its ambient sound, which is now and then a random imitation.
func (m *Mob) parrotAmbient() {
	if m.flags.Has(behavior.FlagSilent) {
		return
	}
	if m.imitateNearby() {
		return
	}
	if r := m.v.rnd; r != nil && r.NextInt(imitateRandomOdds) == 0 {
		im := parrotImitations[r.NextInt(int32(len(parrotImitations)))]
		m.PlaySoundAt(im.sound, m.AttachPos(attachAmbient))
		return
	}
	m.ambientSound()
}

// imitateNearby imitates one of the monsters within 20 blocks of the parrot, picked at
// random, once in 800 ambient sounds; false when it did not.
func (m *Mob) imitateNearby() bool {
	r := m.v.rnd
	if r == nil || m.v.r == nil || r.NextInt(imitateNearbyOdds) != imitateNearbyOdds-1 {
		return false
	}
	b := m.body.Box
	lo := behavior.Vec3{X: b.Min.X - imitateReach, Y: b.Min.Y - imitateReach, Z: b.Min.Z - imitateReach}
	hi := behavior.Vec3{X: b.Max.X + imitateReach, Y: b.Max.Y + imitateReach, Z: b.Max.Z + imitateReach}
	all := m.rt.Env.Entities(m.v.r, m.imitateNear[:0], m.id, behavior.Box{Min: lo, Max: hi})
	near := all[:0]
	for _, a := range all {
		if monsterTypes[a.Type()] {
			near = append(near, a)
		}
	}
	defer func() { clear(all); m.imitateNear = all[:0] }()
	if len(near) == 0 {
		return false
	}
	sound, ok := imitation(near[r.NextInt(int32(len(near)))].Type())
	if !ok {
		return false
	}
	m.PlaySoundAt(sound, m.AttachPos(attachAmbient))
	return true
}

// DanceStart is a jukebox starting a song at centre: a parrot within 10 blocks of it
// dances until the song stops or it goes too far. Runs: the region's goroutine, outside the
// think phase.
func (m *Mob) DanceStart(centre behavior.Vec3, source uint64) {
	if !m.isParrot() || m.Dead() || dist(m.body.Pos, centre) > danceReach {
		return
	}
	m.SetFlag(flagDancing, true)
	m.dance = dancing{at: centre, source: source, active: true, has: true}
}

// DanceStop is the jukebox's song stopping: the parrot it set dancing stops. Runs: the
// region's goroutine, outside the think phase.
func (m *Mob) DanceStop(source uint64) {
	if !m.dance.active || m.dance.source != source {
		return
	}
	m.dance.active = false
	m.SetFlag(flagDancing, false)
}

// danceTick stops a parrot dancing once it is more than 10 blocks from the jukebox.
func (m *Mob) danceTick() {
	if m.dance.has && !m.Removed() && dist(m.body.Pos, m.dance.at) > danceReach {
		m.SetFlag(flagDancing, false)
	}
}

// parrotShielded reports that a riding parrot takes no damage of the cause: all but the
// void's.
func (m *Mob) parrotShielded(cause int) bool {
	return m.isParrot() && m.ride.vehicle != behavior.NoID && cause != damageVoid
}

// SetSitting implements state.Sitter: a parrot sits down only on the ground; standing up
// always works.
func (m *Mob) SetSitting(on bool) {
	if on && m.isParrot() && !m.body.OnGround {
		return
	}
	m.SetFlag(behavior.FlagSitting, on)
}

// CanBePulledIn reports that a vehicle that takes those it touches may take the mob: a
// parrot only on the ground and not sitting.
func (m *Mob) CanBePulledIn() bool {
	return !m.isParrot() || m.body.OnGround && !m.flags.Has(behavior.FlagSitting)
}
