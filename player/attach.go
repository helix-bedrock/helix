package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// AttachPoint is a named point on an entity's body, BDS's ActorLocation. Items, sounds and
// pulls start from or aim at one: a fishing hook is cast from the drop point and reels in
// toward the head, a thrown item's sound plays at the drop point, a bow's at the weapon point.
type AttachPoint uint8

// The attach points, in BDS's order (switches on these numbers).
const (
	AttachFeet AttachPoint = iota
	AttachBody
	AttachWeapon
	AttachHead
	AttachDrop
	AttachExplosion
	AttachEyes
	AttachBreathing
	AttachMouth
)

// The player's attach point offsets, from BDS 1.26.60. A player's position is its standing
// eyes (OffsetsComponent height offset 1.62001, set by the Player constructor), and the
// player sets none of the head, eyes, breathing or mouth offsets, so those four points are
// its eyes in its current pose (EyeHeight; BDS 1.26.70's camera offset). The drop offset is the one every actor starts with:
// 0.2 down and 0.15 ahead, turned with the yaw.
const (
	attachDropDown  = 0.2
	attachDropAhead = 0.15
)

// AttachPos returns where point a is on the player now, as BDS's attach position
// (through) works it out for a player:
//   - feet and explosion: the position less posHeight;
//   - body and weapon: the middle of the bounding box;
//   - head, eyes, breathing, mouth: the eyes in the current pose (EyePosition);
//   - drop: the eyes, 0.2 down and 0.15 ahead along the yaw.
//
// The zero vector if the player is not in a world. Runs: the player's region.
func (p *Player) AttachPos(a AttachPoint) mgl32.Vec3 {
	if p.entity == nil {
		return mgl32.Vec3{}
	}
	switch a {
	case AttachFeet, AttachExplosion:
		return p.entity.Position().Sub(mgl32.Vec3{0, posHeight, 0})
	case AttachBody, AttachWeapon:
		lo, hi, _ := p.BlastBox()
		return lo.Add(hi).Mul(0.5)
	}
	eyes := p.EyePosition()
	if a != AttachDrop {
		return eyes
	}
	yaw := float64(p.entity.Rotation().Yaw) * math.Pi / 180
	return eyes.Add(mgl32.Vec3{
		-float32(math.Sin(yaw)) * attachDropAhead,
		-attachDropDown,
		float32(math.Cos(yaw)) * attachDropAhead,
	})
}
