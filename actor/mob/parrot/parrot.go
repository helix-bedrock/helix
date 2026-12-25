// Package parrot is whom a parrot imitates and how often, as BDS 1.26.70's parrot class. Its dance to a
// jukebox is the client's own: BDS sends no dance flag or anything else for it, so Helix sends
// nothing either.
//
// API: internal (one mob's own numbers; actor/mob is the way to a parrot).
package parrot

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/protocol/packet"
)

const (
	// Reach is how far past its box it looks for a monster to imitate.
	Reach = 20
	// nearbyOdds is the one in how many ambient sounds a parrot tries to imitate a monster near
	// it.
	nearbyOdds = 800
	// randomOdds is the one in how many ambient sounds it imitates any monster.
	randomOdds = 1000
)

// imitations are the sounds a parrot imitates each mob with, in the order BDS keeps
// them, which its random imitation draws from.
var imitations = []struct {
	// typ is the mob's type, sound the level sound event it is imitated with.
	typ, sound string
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

// Imitation is the sound a parrot imitates the type with, false for none.
func Imitation(typ string) (sound string, ok bool) {
	for _, im := range imitations {
		if im.typ == typ {
			return im.sound, true
		}
	}
	return "", false
}

// TriesNearby draws whether an ambient sound looks for a monster near the parrot to imitate.
func TriesNearby(rnd behavior.Random) bool { return rnd.NextInt(nearbyOdds) == nearbyOdds-1 }

// Random draws whether an ambient sound imitates any monster at all, and which.
func Random(rnd behavior.Random) (sound string, ok bool) {
	if rnd.NextInt(randomOdds) != 0 {
		return "", false
	}
	return imitations[rnd.NextInt(int32(len(imitations)))].sound, true
}
