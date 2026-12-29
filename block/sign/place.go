package sign

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/world/cube"
)

// rotations is how many ways a standing sign turns.
const rotations = 16

// Each side's Y rotation as BDS gives it, by facing_direction from north on (north, south, west,
// east).
var (
	wallYaw    = [4]float64{360, 180, 270, 90}
	hangingYaw = [4]float64{180, 0, 90, -90}
)

// IsBlock reports whether name is a sign or hanging sign block.
func IsBlock(name string) bool {
	return blockfamily.StandingSign.Has(name) || blockfamily.WallSign.Has(name) || blockfamily.HangingSign.Has(name)
}

// Pair is the blocks a sign item places, by name.
type Pair struct {
	// Standing is the sign on top of a block, Wall the one on its side.
	Standing, Wall string
}

// Table says which signs belong together: an item and its two blocks, whose names do not follow
// from each other's for every wood. It does not change after Load, so any region may read it.
type Table struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	// placed are the blocks of each sign item.
	placed map[string]Pair
	// items is the item each sign block, a hanging one too, is picked as.
	items map[string]string
}

// Load reads the signs from what each sign block drops: its item.
func Load() (*Table, error) {
	drops, err := data.BlockDrops()
	if err != nil {
		return nil, err
	}
	t := &Table{placed: map[string]Pair{}, items: map[string]string{}}
	for name, d := range drops {
		if !IsBlock(name) || d.Drops == nil {
			continue
		}
		item := d.Drops.Name
		t.items[name] = item
		pair := t.placed[item]
		switch {
		case blockfamily.StandingSign.Has(name):
			pair.Standing = name
		case blockfamily.WallSign.Has(name):
			pair.Wall = name
		default:
			continue
		}
		t.placed[item] = pair
	}
	return t, nil
}

// Placed is the blocks a sign item places, false for an item that is no standing sign.
func (t *Table) Placed(item string) (Pair, bool) {
	p, ok := t.placed[item]
	return p, ok
}

// Item is the item a sign block is picked as, empty for a block that is no sign.
func (t *Table) Item(block string) string { return t.items[block] }

// rotation is the way a standing sign placed by someone looking along yaw faces.
func rotation(yaw float32) int32 {
	return int32(math.Floor(float64((yaw+180)*rotations/360+0.5))) & (rotations - 1)
}

// StandingStates are the states of a standing sign placed by someone looking along yaw.
func StandingStates(yaw float32) map[string]any {
	return map[string]any{statename.GroundSignDirection: rotation(yaw)}
}

// WallStates are the states of a sign on side of a block.
func WallStates(side cube.Face) map[string]any {
	return map[string]any{statename.FacingDirection: int32(side)}
}

// HangingStates are the states of a hanging sign placed on the side clicked by someone looking along
// yaw. Under a block it hangs from the block, turned sixteen ways when attached, else four; on any
// other side it hangs across that side's axis.
func HangingStates(yaw float32, clicked cube.Face, attached bool) map[string]any {
	states := map[string]any{statename.Hanging: uint8(0), statename.AttachedBit: uint8(0), statename.GroundSignDirection: int32(0), statename.FacingDirection: int32(0)}
	if clicked != cube.FaceDown {
		states[statename.FacingDirection] = int32(sideFacing(yaw, clicked))
		return states
	}
	states[statename.Hanging] = uint8(1)
	states[statename.FacingDirection] = int32(direction.FromSteps((yaw+180)*4/360 + 0.5).Opposite().Face())
	if attached {
		states[statename.AttachedBit] = uint8(1)
		states[statename.GroundSignDirection] = rotation(yaw)
	}
	return states
}

// sideFacing is the facing of a sign hung from a side: the first of the directions the
// player looks along that crosses the clicked face's axis, turned to face the player. Clicked
// on top, either axis does, whichever the player looks along more.
func sideFacing(yaw float32, f cube.Face) cube.Face {
	rad := direction.Radians(float64(yaw))
	dx, dz := -math.Sin(rad), math.Cos(rad)
	alongX := f == cube.FaceNorth || f == cube.FaceSouth || f == cube.FaceUp && math.Abs(dx) > math.Abs(dz)
	if alongX {
		if dx > 0 {
			return cube.FaceWest
		}
		return cube.FaceEast
	}
	if dz > 0 {
		return cube.FaceNorth
	}
	return cube.FaceSouth
}

// yawOf is the Y rotation in degrees of the sign block name with states.
func yawOf(name string, states map[string]any) float64 {
	turned, _ := states[statename.GroundSignDirection].(int32)
	facing, _ := states[statename.FacingDirection].(int32)
	attached, _ := states[statename.AttachedBit].(uint8)
	hanging := blockfamily.HangingSign.Has(name)
	side := facing - int32(cube.FaceNorth)
	switch {
	case hanging && attached == 0:
		if side < 0 || int(side) >= len(hangingYaw) {
			return 0
		}
		return hangingYaw[side]
	case blockfamily.WallSign.Has(name):
		if side < 0 || int(side) >= len(wallYaw) {
			return 0
		}
		return wallYaw[side] + plainTurn
	case hanging:
		return math.Mod(float64(turned)*360/rotations+180, 360)
	}
	return math.Mod(float64(turned)*360/rotations+180+plainTurn, 360)
}

// plainTurn turns standing and wall signs from the rotation read in BDS to
// the one the side rule needs: tested in game, BDS's numbers as read gave the back side to
// a player in front of a wall sign, while hanging signs, read the same way, were right.
const plainTurn = 180

// BackFaces reports whether someone at at sees the back of the sign block name with states at pos,
// BDS's rule: the viewer's side of the line through the sign's middle along its rotation. Helix
// takes the block's middle where BDS takes the middle of the sign's shape.
func BackFaces(name string, states map[string]any, pos cube.Pos, at mgl32.Vec3) bool {
	rad := direction.Radians(yawOf(name, states))
	cx, cz := float64(pos[0])+0.5, float64(pos[2])+0.5
	return (float64(at[0])-cx)*-math.Sin(rad)+(float64(at[2])-cz)*math.Cos(rad) < 0
}
