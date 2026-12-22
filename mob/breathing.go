package mob

import (
	"math"

	"github.com/helix-bedrock/helix-data/entityname"
)

// breathRatio is where a mob's breathing point sits, as parts of its collision box: up
// is times the height, forward times the width. BDS's look control aims from this point.
type breathRatio struct {
	up, forward float32
}

// mobBreath and mobHead are the breathing and head points BDS's base mob constructor gives
// every mob (zombies, skeletons, spiders, fish...): nine and eight and a half tenths of the
// height up. The classes in breathRatioOf set their own.
const (
	mobBreathUp = 0.9
	mobHeadUp   = 0.85
	// animalHeadForward is how far ahead of the box centre an animal's head is, as a share of
	// its box width.
	animalHeadForward = 0.85
)

// breathRatioOf gives BDS 1.26.60's breathing point for a mob type. Some actor classes
// (every Animal, villagers, creepers, witches, guardians and a few more) set their own in
// their constructors; every other mob keeps the base mob's, mobBreathUp.
func breathRatioOf(typ string) breathRatio {
	switch typ {
	case entityname.Cow, "minecraft:chicken", entityname.Pig, entityname.Sheep, entityname.Wolf,
		"minecraft:rabbit", entityname.Ocelot, entityname.Cat, entityname.Llama,
		entityname.TraderLlama, entityname.PolarBear, entityname.Panda, entityname.Bee,
		entityname.Goat, entityname.Camel, entityname.CamelHusk, entityname.Sniffer,
		entityname.Horse, entityname.Donkey, entityname.Mule,
		entityname.SkeletonHorse, entityname.ZombieHorse, entityname.Fox, entityname.Frog,
		entityname.Axolotl, entityname.Mooshroom, entityname.Strider,
		entityname.Parrot, entityname.Turtle,
		entityname.Villager, entityname.VillagerV2, entityname.Creaking:
		return breathRatio{up: 0.85}
	case entityname.Creeper, entityname.Witch, entityname.Guardian, entityname.ElderGuardian,
		entityname.Shulker:
		return breathRatio{up: 0.9}
	case entityname.Armadillo:
		return breathRatio{up: 0.84}
	case entityname.HappyGhast:
		return breathRatio{up: 0.2, forward: 0.45}
	case entityname.Breeze:
		return breathRatio{up: 0.76}
	case "minecraft:pufferfish":
		return breathRatio{up: 0.5}
	case entityname.EnderDragon:
		return breathRatio{up: 0.25}
	case entityname.Ghast:
		return breathRatio{up: 0.2, forward: 0.5}
	case entityname.Nautilus:
		return breathRatio{up: 0.2, forward: -0.5}
	}
	return breathRatio{up: mobBreathUp}
}

// breathingPos is the mob's breathing point: its position plus the offset, turned by the
// body's yaw as BDS turns attach points.
func (m *Mob) breathingPos() (x, y, z float32) {
	fwd := m.breath.forward * m.body.Width
	a := float64(m.bodyYaw * -math.Pi / 180)
	p := m.body.Pos
	return p.X + fwd*float32(math.Sin(a)), p.Y + m.breath.up*m.body.Height, p.Z + fwd*float32(math.Cos(a))
}

// headRatioOf gives BDS 1.26.70's head point for a mob type, as shares of its collision box.
// The base mob's is over the box centre; every animal's is ahead of it, and a few classes
// set their own. A pufferfish's class turns its head point off, which leaves it at the feet.
func headRatioOf(typ string) eyeRatio {
	switch typ {
	case "minecraft:pufferfish":
		return eyeRatio{}
	case entityname.Panda:
		return eyeRatio{up: 0.95, forward: animalHeadForward}
	case entityname.Armadillo:
		return eyeRatio{up: 0.84, forward: 0.6}
	case entityname.Breeze:
		return eyeRatio{up: 0.7}
	case entityname.EnderDragon:
		return eyeRatio{up: 0.25, forward: -0.4375}
	case entityname.Ghast, entityname.HappyGhast:
		return eyeRatio{up: 0.5}
	case entityname.Nautilus:
		return eyeRatio{up: 0.25, forward: -0.6}
	}
	if eyeRatioOf(typ).forward == animalEyeForward {
		return eyeRatio{up: mobHeadUp, forward: animalHeadForward}
	}
	return eyeRatio{up: mobHeadUp}
}

// headHeight is how far above its feet the mob's head point is, in blocks. A shulker's is its eyes'.
func (m *Mob) headHeight() float32 {
	if m.typ == entityname.Shulker {
		return m.eyeHeight()
	}
	return m.head.up * m.body.Height
}

// headPos is the mob's head attach point, turned by the head's yaw. BDS's swimming move
// controls aim the look from it.
func (m *Mob) headPos() (x, y, z float32) {
	fwd := m.head.forward * m.body.Width
	a := float64(m.headYaw * -math.Pi / 180)
	p := m.body.Pos
	return p.X + fwd*float32(math.Sin(a)), p.Y + m.headHeight(), p.Z + fwd*float32(math.Cos(a))
}
