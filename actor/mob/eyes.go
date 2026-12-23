package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
)

// eyeRatio is where a mob's eyes sit on its collision box, as BDS's actor classes set their
// eye offset: up is times the box height above the feet, forward times the box width ahead
// of the box centre along the head's yaw. With fixed set, up is a height in blocks that the
// box size does not change. Both follow the scaled box, so babies have their eyes lower.
type eyeRatio struct {
	// up is the share of the box height the eyes sit at (blocks when fixed is set).
	up float32
	// forward is the share of the box width the eyes sit ahead of the box centre.
	forward float32
	// fixed makes up a height in blocks rather than a share of the height.
	fixed bool
}

// eyeRatioOf gives BDS 1.26.70's eye point for a mob type. The base mob puts the eyes nine
// tenths of the height up over the box centre; every animal class puts them forward, toward
// the head; a few classes set their own.
func eyeRatioOf(typ string) eyeRatio {
	switch typ {
	case entityname.Panda:
		return eyeRatio{up: 0.98, forward: 0.9}
	case entityname.Armadillo:
		return eyeRatio{up: 0.4, forward: 0.7}
	case entityname.Cow, "minecraft:chicken", entityname.Pig, entityname.Sheep, entityname.Wolf,
		"minecraft:rabbit", entityname.Ocelot, entityname.Cat, entityname.Llama,
		entityname.TraderLlama, entityname.PolarBear, entityname.Bee,
		entityname.Goat, entityname.Camel, entityname.CamelHusk, entityname.Sniffer,
		entityname.Horse, entityname.Donkey, entityname.Mule,
		entityname.SkeletonHorse, entityname.ZombieHorse, entityname.Fox, entityname.Frog,
		entityname.Axolotl, entityname.Mooshroom, entityname.Strider,
		entityname.Parrot, entityname.Turtle:
		return eyeRatio{up: mobEyeUp, forward: animalEyeForward}
	case entityname.Guardian, entityname.ElderGuardian:
		return eyeRatio{up: 0.5}
	case entityname.Breeze:
		return eyeRatio{up: 0.76}
	case entityname.Creaking:
		return eyeRatio{up: 0.85}
	case entityname.Ghast, entityname.HappyGhast:
		return eyeRatio{up: 0.65, forward: 0.5}
	case entityname.Nautilus:
		return eyeRatio{up: 0.3, forward: -0.6}
	case entityname.Endermite:
		return eyeRatio{up: 0.1, fixed: true}
	}
	return eyeRatio{up: mobEyeUp}
}

const (
	// mobEyeUp is the base mob's eye height, as a share of its box height.
	mobEyeUp = 0.9
	// animalEyeForward is how far ahead of the box centre an animal's eyes are, as a share of
	// its box width.
	animalEyeForward = 0.85
	// shulkerEyeUp and shulkerSideEyeUp are a shulker's eye height as a share of its box
	// height: on a floor or ceiling, and on a wall.
	shulkerEyeUp     = 0.4
	shulkerSideEyeUp = 0.5
)

// Eyes is the entity's eye position: its eye height up from the feet and, for the classes
// that have one, its eye offset ahead of the box centre, turned by the head's yaw.
func (m *Mob) Eyes() behavior.Vec3 {
	p := m.body.Pos
	p.Y += m.eyeHeight()
	if f := m.eye.forward * m.body.Width; f != 0 {
		a := float64(m.headYaw * -math.Pi / 180)
		p.X += f * float32(math.Sin(a))
		p.Z += f * float32(math.Cos(a))
	}
	return p
}

// EyeHeight is how far above its feet the mob's eyes are, in blocks: what commands anchored
// at its eyes start from.
func (m *Mob) EyeHeight() float32 { return m.eyeHeight() }

// Head is the mob's head attach point, BDS's head location: where its helmet sounds and an
// ominous trial spawner drops an item over it.
func (m *Mob) Head() behavior.Vec3 { return m.AttachPos(attachHead) }

// eyeHeight is how far above its feet the mob's eyes are, in blocks.
func (m *Mob) eyeHeight() float32 {
	switch {
	case m.eye.fixed:
		return m.eye.up
	case m.typ == entityname.Shulker:
		if m.shulker.face <= faceTop {
			return shulkerEyeUp * m.body.Height
		}
		return shulkerSideEyeUp * m.body.Height
	}
	return m.eye.up * m.body.Height
}
