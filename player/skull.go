package player

import (
	"math"
	"strings"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Skulls and heads, matching BDS's skull item: the block takes the face clicked, and one
// stood on a block gets a block entity that turns it to one of sixteen directions, the way
// the player looks.

// skullEntity is a skull's block entity: how far it is turned, in degrees.
type skullEntity struct{ rotation float32 }

// SaveData is the skull as BDS saves it.
func (e skullEntity) SaveData(pos cube.Pos) map[string]any {
	return map[string]any{
		nbtkey.ID: nbtkey.BlockEntitySkull, nbtkey.IsMovable: uint8(1),
		nbtkey.X: int32(pos[0]), nbtkey.Y: int32(pos[1]), nbtkey.Z: int32(pos[2]), //nolint:gosec // block coordinates fit int32
		nbtkey.Rotation: e.rotation, "SkullType": uint8(0), "MouthMoving": uint8(0), "MouthTickCount": int32(0), "DoingAnimation": uint8(0),
	}
}

// NetworkData is the same.
func (e skullEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// isSkull reports a skull or head block.
func isSkull(name string) bool {
	return strings.HasSuffix(name, "_skull") || strings.HasSuffix(name, "_head")
}

// placedSkull gives a skull just placed its block entity, turned to the player when it
// stands on a block.
func (p *Player) placedSkull(r *world.Region, pl *Placement) {
	if !isSkull(p.s.reg.Blocks.Name(pl.Block)) {
		return
	}
	var e skullEntity
	if cube.Face(pl.Face) == cube.FaceUp {
		e.rotation = float32(math.Floor(float64(p.entity.Rotation().Yaw*16/360+0.5))) * 22.5
	}
	if r.SetBlockEntity(pl.Pos, e) {
		r.SendBlockEntity(pl.Pos)
	}
}
