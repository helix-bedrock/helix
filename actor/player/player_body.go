package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The player's body: where its feet, eyes and head are and how large its box is, in each pose.
// Every other place asks the methods and functions here and adds no height or width itself.

const (
	// posHeight is how far above its feet a player's position is, in every pose: the client
	// sends and is sent this point, and BDS keeps it there when the player sneaks, swims or
	// sleeps. It is the standing eye height (StandEyeHeight); where the player looks from in
	// its current pose is EyeHeight.
	posHeight = behavior.PlayerHeldHeight
	// playerWidth is the width of the player's box in every pose but asleep or dead.
	playerWidth = 0.6
	// playerHeight is the height of the player's box standing.
	playerHeight = 1.8
	// sneakHeight is the box's height while sneaking (BDS 1.26.70 capture: the middle of a
	// sneaking player is 0.745 above its feet).
	sneakHeight = 1.49
	// lowHeight is the box's height while swimming, crawling or gliding: as low as it is wide.
	lowHeight = playerWidth
	// sleepSize is the box of a player asleep or dead, wide and high.
	sleepSize = 0.2
)

// The height of a player's eyes above its feet in the poses where it is not
// StandEyeHeight, matching BDS 1.26.70.
const (
	// eyeSneakDrop is how much lower the eyes are sneaking: 1.27 above the feet.
	eyeSneakDrop = 0.35
	// eyeLowHeight is the eye height swimming, crawling or gliding.
	eyeLowHeight = 0.2
	// eyeSleepHeight is the eye height asleep in a bed.
	eyeSleepHeight = 0.4
	// playerHeadDrop is how far the player's head point is under its eyes: 1.52 above the feet
	// standing, 1.17 sneaking (BDS 1.26.70 captures).
	playerHeadDrop = 0.1
)

// StandEyeHeight is how far a standing player's eyes are above its feet, which is also
// how far above its feet its position is in every pose. Where a player looks from in its
// current pose is Player.EyeHeight.
const StandEyeHeight = posHeight

// feetOf is where the feet of a player are whose position (Entity.Position) is pos.
func feetOf(pos mgl32.Vec3) mgl32.Vec3 { return pos.Sub(mgl32.Vec3{0, posHeight, 0}) }

// positionAt is the position (Entity.Position) of a player whose feet are at feet.
func positionAt(feet mgl32.Vec3) mgl32.Vec3 { return feet.Add(mgl32.Vec3{0, posHeight, 0}) }

// positionIn is the position (Entity.Position) of a player standing on the floor of the block
// at, in its middle.
func positionIn(at cube.Pos) mgl32.Vec3 { return positionAt(floorCenter(at)) }

// floorCenter is the middle of the floor of the block at pos, where what stands in it has its
// feet.
func floorCenter(pos cube.Pos) mgl32.Vec3 { return blockVec(pos).Add(mgl32.Vec3{0.5, 0, 0.5}) }

// standingBox is the box w wide and h high standing at feet.
func standingBox(feet mgl32.Vec3, w, h float32) (lo, hi mgl32.Vec3) {
	return feet.Sub(mgl32.Vec3{w / 2, 0, w / 2}), feet.Add(mgl32.Vec3{w / 2, h, w / 2})
}

// uprightBox is the box of a player standing upright with its feet at feet, for a place no
// player is at yet.
func uprightBox(feet mgl32.Vec3) (lo, hi mgl32.Vec3) {
	return standingBox(feet, playerWidth, playerHeight)
}

// feet is where the player stands: its entity's position is its standing eyes. Runs: the
// player's region.
func (p *Player) feet() mgl32.Vec3 { return feetOf(p.entity.Position()) }

// bodyBox is the player's box where it is, in its current pose: the one box that blocks,
// explosions, mobs and items see, as in BDS. Runs: the player's region.
func (p *Player) bodyBox() (lo, hi mgl32.Vec3) { return p.box(p.entity.Position()) }

// box is bodyBox with the player's position (Entity.Position) at pos.
func (p *Player) box(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	width, height := p.bodySize()
	return standingBox(feetOf(pos), width, height)
}

// bodyCenter is the middle of the player's box, where its water sounds play and the body and
// weapon attach points are. Runs: the player's region.
func (p *Player) bodyCenter() mgl32.Vec3 {
	lo, hi := p.bodyBox()
	return lo.Add(hi).Mul(0.5)
}

// bodySize is how wide and high the player's box is in its current pose, matching BDS:
// tiny asleep or dead, low swimming, crawling and gliding.
func (p *Player) bodySize() (width, height float32) {
	switch {
	case p.sleep.asleep, p.dead():
		return sleepSize, sleepSize
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		return playerWidth, lowHeight
	case p.Moving(MoveSneaking):
		return playerWidth, sneakHeight
	}
	return playerWidth, playerHeight
}

// EyeHeight is how far above its feet the player's eyes are in its current pose, as BDS
// works it out each tick: asleep 0.4, then sneaking 1.27 (sneaking wins over the low
// poses), then swimming, crawling or gliding 0.2, otherwise the standing 1.62. The pose
// counts from the tick it starts, with no easing; the position itself stays posHeight
// above the feet in every pose. Runs: the player's region; elsewhere, State().EyeHeight.
func (p *Player) EyeHeight() float32 {
	switch {
	case p.sleep.asleep:
		return eyeSleepHeight
	case p.Moving(MoveSneaking):
		return posHeight - eyeSneakDrop
	case p.Moving(MoveSwimming), p.Moving(MoveCrawling), p.Gliding():
		return eyeLowHeight
	}
	return posHeight
}

// headHeight is how far above its feet the player's head point is in its current pose: the
// helmet's sound and an ominous trial spawner's item drop start there. Runs: the player's
// region; elsewhere it is read from the pose of its last tick.
func (p *Player) headHeight() float32 { return p.EyeHeight() - playerHeadDrop }

// inRain reports whether it rains on the top of the player's box. Runs: the player's region,
// which is r.
func (p *Player) inRain(r *world.Region) bool {
	lo, hi := p.bodyBox()
	return p.s.inRain(r, mgl32.Vec3{(lo[0] + hi[0]) / 2, hi[1], (lo[2] + hi[2]) / 2})
}

// EyePosition is where the player's eyes are, EyeHeight above its feet in its current
// pose: where it looks, throws and shoots from. Runs: the player's region.
func (p *Player) EyePosition() mgl32.Vec3 {
	if p.entity == nil {
		return mgl32.Vec3{}
	}
	eyes := p.entity.Position()
	eyes[1] += p.EyeHeight() - posHeight
	return eyes
}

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

// The drop point every actor starts with: under the head point and ahead of it, turned with the yaw.
const (
	// attachDropDown is how far the drop point is under the head point.
	attachDropDown = 0.2
	// attachDropAhead is how far it is ahead of them.
	attachDropAhead = 0.15
)

// AttachPos returns where point a is on the player now, as BDS's attach position
// (through) works it out for a player:
//   - feet and explosion: the feet;
//   - body and weapon: the middle of the bounding box;
//   - eyes, breathing, mouth: the eyes in the current pose (EyePosition);
//   - head: playerHeadDrop under the eyes;
//   - drop: the eyes, 0.2 down and 0.15 ahead along the yaw.
//
// The zero vector if the player is not in a world. Runs: the player's region.
func (p *Player) AttachPos(a AttachPoint) mgl32.Vec3 {
	if p.entity == nil {
		return mgl32.Vec3{}
	}
	switch a {
	case AttachFeet, AttachExplosion:
		return p.feet()
	case AttachBody, AttachWeapon:
		return p.bodyCenter()
	}
	eyes := p.EyePosition()
	if a == AttachHead || a == AttachDrop {
		eyes[1] -= playerHeadDrop // the drop point hangs from the head point, as a mob's does
	}
	if a != AttachDrop {
		return eyes
	}
	yaw := radians(float64(p.entity.Rotation().Yaw))
	return eyes.Add(mgl32.Vec3{
		-float32(math.Sin(yaw)) * attachDropAhead,
		-attachDropDown,
		float32(math.Cos(yaw)) * attachDropAhead,
	})
}
