package mob

import (
	"math"

	"github.com/helix-bedrock/helix-data/entityname"
)

// breathRatio is where a mob's breathing point sits, as parts of its collision box: up
// is times the height, forward times the width. BDS's look control aims from this point.
// base is set for mobs with the base mob's points, whose head sits lower than their breath.
type breathRatio struct {
	up, forward float32
	base        bool
}

// mobBreath and mobHead are the breathing and head points BDS's base mob constructor gives
// every mob (zombies, skeletons, spiders, fish...): nine and eight and a half tenths of the
// height up. The classes in breathRatioOf set their own.
const (
	mobBreathUp = 0.9
	mobHeadUp   = 0.85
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
	return breathRatio{up: mobBreathUp, base: true}
}

// breathingPos is the mob's breathing point: its position plus the offset, turned by the
// body's yaw as BDS turns attach points.
func (m *Mob) breathingPos() (x, y, z float32) {
	fwd := m.breath.forward * m.body.Width
	a := float64(m.bodyYaw * -math.Pi / 180)
	p := m.body.Pos
	return p.X + fwd*float32(math.Sin(a)), p.Y + m.breath.up*m.body.Height, p.Z + fwd*float32(math.Cos(a))
}

// headPos is the mob's head attach point, which BDS's swimming move controls aim the look
// from. The classes that set their own breathing point set the head to the same ratio,
// except pufferfish and guardians, whose head stays at the feet while they breathe higher;
// every other mob keeps the base mob's head, mobHeadUp.
func (m *Mob) headPos() (x, y, z float32) {
	switch m.typ {
	case "minecraft:pufferfish", entityname.Guardian, entityname.ElderGuardian:
		p := m.body.Pos
		return p.X, p.Y, p.Z
	}
	if m.breath.base {
		p := m.body.Pos
		return p.X, p.Y + mobHeadUp*m.body.Height, p.Z
	}
	return m.breathingPos()
}
