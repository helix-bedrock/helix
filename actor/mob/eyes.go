package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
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

// The body points of BDS 1.26.70's actor classes. The base mob has them over the box centre, every
// animal class ahead of it, toward the head; a few classes set their own (classes).
var (
	basePoints       = bodyPoints{eye: bodyPoint{up: 0.9}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.9}}
	animalPoints     = bodyPoints{eye: bodyPoint{up: 0.9, forward: 0.85}, head: bodyPoint{up: 0.85, forward: 0.85}, breath: bodyPoint{up: 0.85}}
	pandaPoints      = bodyPoints{eye: bodyPoint{up: 0.98, forward: 0.9}, head: bodyPoint{up: 0.95, forward: 0.85}, breath: bodyPoint{up: 0.85}}
	armadilloPoints  = bodyPoints{eye: bodyPoint{up: 0.4, forward: 0.7}, head: bodyPoint{up: 0.84, forward: 0.6}, breath: bodyPoint{up: 0.84}}
	villagerPoints   = bodyPoints{eye: bodyPoint{up: 0.9}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.85}}
	creakingPoints   = bodyPoints{eye: bodyPoint{up: 0.85}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.85}}
	guardianPoints   = bodyPoints{eye: bodyPoint{up: 0.5}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.9}}
	breezePoints     = bodyPoints{eye: bodyPoint{up: 0.76}, head: bodyPoint{up: 0.7}, breath: bodyPoint{up: 0.76}}
	happyGhastPoints = bodyPoints{eye: bodyPoint{up: 0.65, forward: 0.5}, head: bodyPoint{up: 0.5}, breath: bodyPoint{up: 0.2, forward: 0.45}}
	ghastPoints      = bodyPoints{eye: bodyPoint{up: 0.65, forward: 0.5}, head: bodyPoint{up: 0.5}, breath: bodyPoint{up: 0.2, forward: 0.5}}
	nautilusPoints   = bodyPoints{eye: bodyPoint{up: 0.3, forward: -0.6}, head: bodyPoint{up: 0.25, forward: -0.6}, breath: bodyPoint{up: 0.2, forward: -0.5}}
	endermitePoints  = bodyPoints{eye: bodyPoint{up: 0.1, fixed: true}, head: bodyPoint{up: 0.85}, breath: bodyPoint{up: 0.9}}
	// pufferfishPoints leave the head point at the feet: its class turns it off.
	pufferfishPoints  = bodyPoints{eye: bodyPoint{up: 0.9}, breath: bodyPoint{up: 0.5}}
	enderDragonPoints = bodyPoints{eye: bodyPoint{up: 0.9}, head: bodyPoint{up: 0.25, forward: -0.4375}, breath: bodyPoint{up: 0.25}}
)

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
	return ahead(m.body.Pos, m.EyeHeight(), m.class.points.eye.forward*m.body.Width, m.headYaw)
}

// EyeHeight is how far above its feet the mob's eyes are, in blocks: what commands anchored
// at its eyes start from. A shulker's follow the face it sits on.
func (m *Mob) EyeHeight() float32 {
	if m.class.shulker {
		if m.shulker.face <= faceTop {
			return shulkerEyeUp * m.body.Height
		}
		return shulkerSideEyeUp * m.body.Height
	}
	return m.pointHeight(m.class.points.eye)
}

// Head is the mob's head attach point, turned by the head's yaw: where its helmet sounds, an
// ominous trial spawner drops an item over it and a swimmer's look starts.
func (m *Mob) Head() behavior.Vec3 {
	return ahead(m.body.Pos, m.headHeight(), m.class.points.head.forward*m.body.Width, m.headYaw)
}

// headHeight is how far above its feet the mob's head point is, in blocks. A shulker's is its eyes'.
func (m *Mob) headHeight() float32 {
	if m.class.shulker {
		return m.EyeHeight()
	}
	return m.pointHeight(m.class.points.head)
}

// breathing is the mob's breathing point, turned by the head's yaw: what it breathes with and
// where its look control aims from.
func (m *Mob) breathing() behavior.Vec3 {
	return ahead(m.body.Pos, m.pointHeight(m.class.points.breath), m.class.points.breath.forward*m.body.Width, m.headYaw)
}

// breathingPos is breathing as three numbers.
func (m *Mob) breathingPos() (x, y, z float32) { p := m.breathing(); return p.X, p.Y, p.Z }

// headPos is Head as three numbers.
func (m *Mob) headPos() (x, y, z float32) { p := m.Head(); return p.X, p.Y, p.Z }
