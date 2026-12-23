package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
)

// bodyPoint is where a point of a mob's body sits on its collision box, as BDS's actor classes
// set them: up is times the box height above the feet, forward times the box width ahead of the
// box centre along the head's yaw. Both follow the scaled box, so babies have theirs lower.
type bodyPoint struct {
	// up is the share of the box height the point sits at (blocks when fixed is set).
	up float32
	// forward is the share of the box width the point sits ahead of the box centre.
	forward float32
	// fixed makes up a height in blocks that the box size does not change.
	fixed bool
}

// bodyPoints are the points of a mob type's body.
type bodyPoints struct {
	// eye is where it looks and shoots from.
	eye bodyPoint
	// head is where its ambient and helmet sounds play and swimmers aim their look from.
	head bodyPoint
	// breath is what must be in air for it to breathe, and where the look control aims from.
	breath bodyPoint
}

// bodyPointsOf gives BDS 1.26.70's body points for a mob type. The base mob has them over the
// box centre, every animal class ahead of it, toward the head; a few classes set their own.
func bodyPointsOf(typ string) bodyPoints {
	base := bodyPoints{eye: bodyPoint{up: 0.9}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.9}}
	animal := bodyPoints{eye: bodyPoint{up: 0.9, forward: 0.85}, head: bodyPoint{up: 0.85, forward: 0.85}, breath: bodyPoint{up: 0.85}}
	switch typ {
	case entityname.Cow, entityname.Chicken, entityname.Pig, entityname.Sheep, entityname.Wolf,
		entityname.Rabbit, entityname.Ocelot, entityname.Cat, entityname.Llama,
		entityname.TraderLlama, entityname.PolarBear, entityname.Bee,
		entityname.Goat, entityname.Camel, entityname.CamelHusk, entityname.Sniffer,
		entityname.Horse, entityname.Donkey, entityname.Mule,
		entityname.SkeletonHorse, entityname.ZombieHorse, entityname.Fox, entityname.Frog,
		entityname.Axolotl, entityname.Mooshroom, entityname.Strider,
		entityname.Parrot, entityname.Turtle:
		return animal
	case entityname.Panda:
		animal.eye, animal.head.up = bodyPoint{up: 0.98, forward: 0.9}, 0.95
		return animal
	case entityname.Armadillo:
		return bodyPoints{eye: bodyPoint{up: 0.4, forward: 0.7}, head: bodyPoint{up: 0.84, forward: 0.6}, breath: bodyPoint{up: 0.84}}
	case entityname.Villager, entityname.VillagerV2:
		base.breath.up = 0.85
	case entityname.Creaking:
		base.eye.up, base.breath.up = 0.85, 0.85
	case entityname.Guardian, entityname.ElderGuardian:
		base.eye.up = 0.5
	case entityname.Breeze:
		return bodyPoints{eye: bodyPoint{up: 0.76}, head: bodyPoint{up: 0.7}, breath: bodyPoint{up: 0.76}}
	case entityname.HappyGhast:
		return bodyPoints{eye: bodyPoint{up: 0.65, forward: 0.5}, head: bodyPoint{up: 0.5}, breath: bodyPoint{up: 0.2, forward: 0.45}}
	case entityname.Ghast:
		return bodyPoints{eye: bodyPoint{up: 0.65, forward: 0.5}, head: bodyPoint{up: 0.5}, breath: bodyPoint{up: 0.2, forward: 0.5}}
	case entityname.Nautilus:
		return bodyPoints{eye: bodyPoint{up: 0.3, forward: -0.6}, head: bodyPoint{up: 0.25, forward: -0.6}, breath: bodyPoint{up: 0.2, forward: -0.5}}
	case entityname.Endermite:
		base.eye = bodyPoint{up: 0.1, fixed: true}
	case entityname.Pufferfish:
		// Its class turns the head point off, which leaves it at the feet.
		base.head, base.breath.up = bodyPoint{}, 0.5
	case entityname.EnderDragon:
		base.head, base.breath.up = bodyPoint{up: 0.25, forward: -0.4375}, 0.25
	}
	return base
}

// eyeRatioOf is a mob type's eye point.
func eyeRatioOf(typ string) bodyPoint { return bodyPointsOf(typ).eye }

// headRatioOf is a mob type's head point.
func headRatioOf(typ string) bodyPoint { return bodyPointsOf(typ).head }

// breathRatioOf is a mob type's breathing point.
func breathRatioOf(typ string) bodyPoint { return bodyPointsOf(typ).breath }

const (
	// shulkerEyeUp and shulkerSideEyeUp are a shulker's eye height as a share of its box
	// height: on a floor or ceiling, and on a wall.
	shulkerEyeUp     = 0.4
	shulkerSideEyeUp = 0.5
)

// degToRad and radToDeg turn degrees into radians and back.
const (
	// degToRad is the radians in a degree.
	degToRad = math.Pi / 180
	// radToDeg is the degrees in a radian.
	radToDeg = 180 / math.Pi
)

// ahead is the point up blocks above from and forward blocks ahead of it at a yaw in degrees.
func ahead(from behavior.Vec3, up, forward, yaw float32) behavior.Vec3 {
	from.Y += up
	if forward != 0 {
		a := float64(yaw * -math.Pi / 180)
		from.X += forward * float32(math.Sin(a))
		from.Z += forward * float32(math.Cos(a))
	}
	return from
}

// pointHeight is how far above the feet a body point is now, in blocks.
func (m *Mob) pointHeight(p bodyPoint) float32 {
	if p.fixed {
		return p.up
	}
	return p.up * m.body.Height
}

// Eyes is the entity's eye position: its eye height up from the feet and, for the classes
// that have one, its eye offset ahead of the box centre, turned by the head's yaw.
func (m *Mob) Eyes() behavior.Vec3 {
	return ahead(m.body.Pos, m.EyeHeight(), m.eye.forward*m.body.Width, m.headYaw)
}

// EyeHeight is how far above its feet the mob's eyes are, in blocks: what commands anchored
// at its eyes start from. A shulker's follow the face it sits on.
func (m *Mob) EyeHeight() float32 {
	if m.typ == entityname.Shulker {
		if m.shulker.face <= faceTop {
			return shulkerEyeUp * m.body.Height
		}
		return shulkerSideEyeUp * m.body.Height
	}
	return m.pointHeight(m.eye)
}

// Head is the mob's head attach point, turned by the head's yaw: where its helmet sounds, an
// ominous trial spawner drops an item over it and a swimmer's look starts.
func (m *Mob) Head() behavior.Vec3 {
	return ahead(m.body.Pos, m.headHeight(), m.head.forward*m.body.Width, m.headYaw)
}

// headHeight is how far above its feet the mob's head point is, in blocks. A shulker's is its eyes'.
func (m *Mob) headHeight() float32 {
	if m.typ == entityname.Shulker {
		return m.EyeHeight()
	}
	return m.pointHeight(m.head)
}

// breathing is the mob's breathing point, turned by the head's yaw: what it breathes with and
// where its look control aims from.
func (m *Mob) breathing() behavior.Vec3 {
	return ahead(m.body.Pos, m.pointHeight(m.breath), m.breath.forward*m.body.Width, m.headYaw)
}

// breathingPos is breathing as three numbers.
func (m *Mob) breathingPos() (x, y, z float32) { p := m.breathing(); return p.X, p.Y, p.Z }

// headPos is Head as three numbers.
func (m *Mob) headPos() (x, y, z float32) { p := m.Head(); return p.X, p.Y, p.Z }
