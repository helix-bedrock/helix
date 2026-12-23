package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol/packet"
)

// The parrot's own rules, as BDS 1.26.60's Parrot class: it imitates monsters, sits down
// only on the ground, is not pulled into a vehicle while it sits, and takes no damage but the
// void's while it rides (a player's shoulder). Its dance to a jukebox is the client's own: BDS
// sends no dance flag or anything else for it, so Helix sends nothing either.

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
)

// parrotImitations are the sounds a parrot imitates each mob with, in the order BDS keeps
// them, which its random imitation draws from.
var parrotImitations = []struct {
	typ   string
	sound string
}{
	{entityname.Frostbite, packet.SoundEventImitateFrostbite},
	{entityname.CamelHusk, packet.SoundEventImitateCamelHusk},
	{entityname.Parched, packet.SoundEventImitateParched},
	{entityname.ZombieVillager, packet.SoundEventImitateZombieVillager},
	{entityname.Zombie, packet.SoundEventImitateZombie},
	{entityname.Wolf, packet.SoundEventImitateWolf},
	{entityname.WitherSkeleton, packet.SoundEventImitateWitherSkeleton},
	{entityname.Witch, packet.SoundEventImitateWitch},
	{entityname.Spider, packet.SoundEventImitateSpider},
	{entityname.Warden, packet.SoundEventImitateWarden},
	{entityname.Slime, packet.SoundEventImitateSlime},
	{entityname.Vex, packet.SoundEventImitateVex},
	{entityname.Skeleton, packet.SoundEventImitateSkeleton},
	{entityname.Silverfish, packet.SoundEventImitateSilverfish},
	{entityname.PolarBear, packet.SoundEventImitatePolarBear},
	{entityname.MagmaCube, packet.SoundEventImitateMagmaCube},
	{entityname.Ravager, packet.SoundEventImitateRavager},
	{entityname.Shulker, packet.SoundEventImitateShulker},
	{entityname.ZombiePigman, packet.SoundEventImitateZombiePigman},
	{entityname.Husk, packet.SoundEventImitateHusk},
	{entityname.Guardian, packet.SoundEventImitateGuardian},
	{entityname.Ghast, packet.SoundEventImitateGhast},
	{entityname.Vindicator, packet.SoundEventImitateVindicationIllager},
	{entityname.EvocationIllager, packet.SoundEventImitateEvocationIllager},
	{entityname.Enderman, packet.SoundEventImitateEnderman},
	{entityname.HappyGhast, packet.SoundEventImitateHappyGhast},
	{entityname.Creeper, packet.SoundEventImitateCreeper},
	{entityname.Pillager, packet.SoundEventImitatePillager},
	{entityname.Endermite, packet.SoundEventImitateEndermite},
	{entityname.Wither, packet.SoundEventImitateWither},
	{entityname.Stray, packet.SoundEventImitateStray},
	{entityname.Drowned, packet.SoundEventImitateDrowned},
	{entityname.CaveSpider, packet.SoundEventImitateCaveSpider},
	{entityname.EnderDragon, packet.SoundEventImitateEnderDragon},
	{entityname.Zoglin, packet.SoundEventImitateZoglin},
	{entityname.ElderGuardian, packet.SoundEventImitateElderGuardian},
	{entityname.Blaze, packet.SoundEventImitateBlaze},
	{entityname.Breeze, packet.SoundEventImitateBreeze},
	{entityname.Creaking, packet.SoundEventImitateCreaking},
	{entityname.ZombieVillagerV2, packet.SoundEventImitateZombieVillager},
	{entityname.Phantom, packet.SoundEventImitatePhantom},
	{entityname.Bogged, packet.SoundEventImitateBogged},
}

// MonsterType reports the types BDS counts as monsters (its Monster actor type), the ones a
// conduit attacks.
func MonsterType(typ string) bool { return classOf(typ).monster }

// imitation is the sound a parrot imitates the type with, false for none.
func imitation(typ string) (string, bool) {
	for _, im := range parrotImitations {
		if im.typ == typ {
			return im.sound, true
		}
	}
	return "", false
}

// isParrot reports that the mob is a parrot, which has the Parrot class's rules.
func (m *Mob) isParrot() bool { return m.class.parrot }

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
		m.playSoundNamed(im.sound, m.AttachPos(attachHead))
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
		if MonsterType(a.Type()) {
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
	m.playSoundNamed(sound, m.AttachPos(attachHead))
	return true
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
