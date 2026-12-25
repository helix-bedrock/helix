// Package shulker is where a shulker sits, how its shell opens and its odds, as BDS's shulker
// has them. The faces it sticks to, the blocks it tries and the rolls it makes are here; looking
// at the blocks and moving the mob is actor/mob's.
//
// API: internal (one mob's own numbers; actor/mob is the way to a shulker).
package shulker

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
)

const (
	// TeleportTries are the random blocks a teleport tries.
	TeleportTries = 5
	// Size is the width and height a shulker's actor data carries, in blocks.
	Size = 1
	// EventTeleport is the teleport game event.
	EventTeleport = "teleport"

	// Down is the face of a shulker on a floor.
	Down uint8 = 0
	// Up is the face of a shulker on a ceiling.
	Up uint8 = 1

	// closedArmor is its armour while closed.
	closedArmor = 20
	// teleportReach is how far a teleport reaches on each axis.
	teleportReach = 8
	// hurtTeleport is the 1 in n chance a hit under half health teleports it.
	hurtTeleport = 4
	// copyBox is how many times bigger than its box the box is where the other shulkers are
	// counted, copyOdds how much each lowers the chance of a copy.
	copyBox  = 8
	copyOdds = 5
	// peekStep is how far the shell's opening moves toward its target each tick, peekFull the
	// peek of a shell fully open.
	peekStep = 0.05
	peekFull = 100
	// boxHeight is a shut shulker's box height before the shrink, boxShrink how much each side
	// of the box is pulled in, in blocks.
	boxHeight = 0.98
	boxShrink = 0.0001
	// eyeUp and sideEyeUp are its eye height as a share of its box height: on a floor or
	// ceiling, and on a wall.
	eyeUp     = 0.4
	sideEyeUp = 0.5
)

// faces are the steps from the shulker's block to the block it sticks to, by face: down, up,
// north, south, west, east.
var faces = [6]behavior.Pos{{Y: -1}, {Y: 1}, {Z: -1}, {Z: 1}, {X: -1}, {X: 1}}

// Faces is how many faces there are to stick to, tried from 0 up.
const Faces = uint8(len(faces))

// State is where a shulker sits and how far open it is drawn.
type State struct {
	// Face is the face it sticks to, Pos its block; Attached is set once it has one.
	Face     uint8
	Pos      behavior.Pos
	Attached bool
	// Sent is set once the actor data was written.
	Sent bool
	// WaitSeat is set on a shulker loaded from disk until its first tick has passed: the
	// vehicle it was saved in seats it again on its own tick, and until then the shulker must
	// not fit its box to a block or stick to one, as in BDS it is riding from the moment it
	// loads.
	WaitSeat bool
	// Peek is how far open the shell is drawn, 0 shut to 1 fully open. The box grows with it.
	Peek float32
}

// Sit makes p the shulker's block.
func (s *State) Sit(p behavior.Pos) { s.Pos, s.Attached = p, true }

// Step moves the shell's drawn opening one tick toward the peek actor data, as BDS animates it.
func (s *State) Step(peek int32) {
	target := float32(peek) / peekFull
	switch {
	case s.Peek < target:
		s.Peek = min(s.Peek+peekStep, target)
	case s.Peek > target:
		s.Peek = max(s.Peek-peekStep, target)
	}
}

// Box is the box of the shulker standing at p, as BDS works it out: its block, 0.98 high, grown
// out of the face it sticks to by how far the shell is open (eased, so it grows slowly at first),
// and shrunk a little on every side.
func (s *State) Box(p behavior.Vec3) behavior.Box {
	open := 0.5 - 0.5*float32(math.Cos(float64(s.Peek)*math.Pi))
	lo := behavior.Vec3{X: p.X - 0.5, Y: p.Y, Z: p.Z - 0.5}
	hi := behavior.Vec3{X: p.X + 0.5, Y: p.Y + boxHeight, Z: p.Z + 0.5}
	// It opens away from the block it sticks to.
	switch d := faces[s.Face]; {
	case d.Y < 0:
		hi.Y += open
	case d.Y > 0:
		lo.Y -= open
	case d.Z < 0:
		hi.Z += open
	case d.Z > 0:
		lo.Z -= open
	case d.X < 0:
		hi.X += open
	case d.X > 0:
		lo.X -= open
	}
	return behavior.Box{
		Min: behavior.Vec3{X: lo.X + boxShrink, Y: lo.Y + boxShrink, Z: lo.Z + boxShrink},
		Max: behavior.Vec3{X: hi.X - boxShrink, Y: hi.Y - boxShrink, Z: hi.Z - boxShrink},
	}
}

// EyeHeight is how far above its feet a shulker's eyes are, in a box of the height.
func (s *State) EyeHeight(height float32) float32 {
	if s.Face <= Up {
		return eyeUp * height
	}
	return sideEyeUp * height
}

// Support is the block a shulker in block p sticks to by the face.
func Support(p behavior.Pos, face uint8) behavior.Pos {
	d := faces[face]
	return behavior.Pos{X: p.X + d.X, Y: p.Y + d.Y, Z: p.Z + d.Z}
}

// Opens is the block a shulker in block p, stuck by the face, opens towards.
func Opens(p behavior.Pos, face uint8) behavior.Pos {
	d := faces[face]
	return behavior.Pos{X: p.X - d.X, Y: p.Y - d.Y, Z: p.Z - d.Z}
}

// Armor is the armour of a shulker in place of what it wears.
func Armor(open bool) float32 {
	if open {
		return 0
	}
	return closedArmor
}

// TeleportSpot is a random block around at for a teleport to try.
func TeleportSpot(at behavior.Pos, rnd behavior.Random) behavior.Pos {
	x := rnd.NextInt(2*teleportReach+1) - teleportReach
	y := rnd.NextInt(2*teleportReach+1) - teleportReach
	z := rnd.NextInt(2*teleportReach+1) - teleportReach
	return behavior.Pos{X: at.X + x, Y: at.Y + y, Z: at.Z + z}
}

// HurtTeleports reports whether a hit that left the health of most teleports it: under half, 1
// time in 4.
func HurtTeleports(health, most int32, rnd behavior.Random) bool {
	return float64(most)*0.5 > float64(health) && rnd.NextInt(hurtTeleport) == 0
}

// CopyArea is where the other shulkers around one with the box are counted before it leaves a
// copy: its box made 8 times as big.
func CopyArea(box behavior.Box) behavior.Box {
	c := behavior.Vec3{X: (box.Min.X + box.Max.X) / 2, Y: (box.Min.Y + box.Max.Y) / 2, Z: (box.Min.Z + box.Max.Z) / 2}
	h := behavior.Vec3{
		X: (box.Max.X - box.Min.X) * copyBox / 2,
		Y: (box.Max.Y - box.Min.Y) * copyBox / 2,
		Z: (box.Max.Z - box.Min.Z) * copyBox / 2,
	}
	return behavior.Box{
		Min: behavior.Vec3{X: c.X - h.X, Y: c.Y - h.Y, Z: c.Z - h.Z},
		Max: behavior.Vec3{X: c.X + h.X, Y: c.Y + h.Y, Z: c.Z + h.Z},
	}
}

// Copies reports whether a shulker a bullet teleported leaves a copy, with so many others in its
// CopyArea: always with fewer than 2, 1 in 5 less likely for each after the first.
func Copies(others int, rnd behavior.Random) bool {
	return float32(others-1)/copyOdds <= rnd.NextFloat()
}
