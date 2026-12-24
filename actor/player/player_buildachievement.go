package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// The achievements for what stands or happens in the world rather than for what one player did:
// BDS gives them to everyone near, or to everyone on the server.

const (
	// smeltHoppers is how many hoppers between chests and one furnace the achievement wants.
	smeltHoppers = 3
	// mapWallSide is how many maps the wall of maps has on each side, mapWallReach how many frames
	// to each side of the one just filled are looked at.
	mapWallSide  = 3
	mapWallReach = mapWallSide - 1
	// mapWallSpan is how many frames mapWallReach makes on each side.
	mapWallSpan = 2*mapWallReach + 1
)

// How far from the middle on each axis a player may be to get the achievement of a full beacon, a
// built wither and a piston pulled back by the piston it pushed.
var (
	beaconAwardReach = mgl32.Vec3{10, 7, 10}
	witherAwardReach = mgl32.Vec3{50.5, 50.5, 51.75}
	pistonAwardReach = mgl32.Vec3{32, 32, 32}
)

// awardNear awards achievement id to every player whose eyes are within reach of at on each axis.
// Runs: owner of the region.
func (s *Host) awardNear(r *world.Region, at, reach mgl32.Vec3, id int32) {
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	for _, e := range sc.list {
		if p, ok := e.Owner().(*Player); ok && withinReach(e.Position(), at, reach) {
			p.awardAchievement(id)
		}
	}
}

// withinReach reports whether p is at most reach from at on each axis.
func withinReach(p, at, reach mgl32.Vec3) bool {
	for i := range p {
		if p[i] < at[i]-reach[i] || p[i] > at[i]+reach[i] {
			return false
		}
	}
	return true
}

// awardEveryone awards achievement id to every player online: BDS does not know whose hoppers they
// are, names no player and tells every client. Safe from any goroutine.
func (s *Host) awardEveryone(id int32) {
	if pk := everyonePacket(id); pk != nil {
		s.Broadcast(pk)
	}
}

// everyonePacket is the packet BDS awards achievement id with to everyone: it names no player.
func everyonePacket(id int32) *packet.Event {
	pk, _ := achievementPacket(noPlayerID, id).(*packet.Event)
	if pk != nil {
		pk.UsePlayerID = false
	}
	return pk
}

// noPlayerID is the unique ID BDS names when an event is about no player.
const noPlayerID = -1

// AwardDragonRespawn awards every player in the End the achievement for the ender dragon's return.
// Safe from any goroutine.
func (s *Host) AwardDragonRespawn() {
	for _, p := range s.global.online() {
		p.Run(func(p *Player) {
			if p.entity == nil {
				return
			}
			if r := p.entity.Region(); r != nil && s.dimensionID(r.Dimension()) == int32(mcdb.End) {
				p.awardAchievement(protocol.AchievementTheEndAgain)
			}
		})
	}
}

// AwardInception awards everyone near the piston at pos, which a piston it pushed is pulling back.
// Runs: owner of the region.
func (s *Host) AwardInception(r *world.Region, pos cube.Pos) {
	s.awardNear(r, blockVec(pos), pistonAwardReach, protocol.AchievementInception)
}

// plainContainer reports whether these slots are a chest's of any kind, a barrel's, a shulker
// box's, a chest cart's or a chest boat's.
func (c *Chest) plainContainer() bool {
	return !c.ender && (c.machine == nil || c.machine.window == byte(protocol.ContainerTypeContainer) || c.travels())
}

// travels reports whether these slots are a chest cart's or a chest boat's.
func (c *Chest) travels() bool {
	return c.machine != nil && (c.machine.window == byte(protocol.ContainerTypeCartChest) || c.machine.window == byte(protocol.ContainerTypeChestBoat))
}

// AwardSmeltEverything looks at the furnace the hopper at pos feeds or empties and awards everyone
// online when smeltHoppers hoppers join it to chests. Runs: owner of the region.
func (s *Host) AwardSmeltEverything(r *world.Region, pos cube.Pos) {
	furnace, ok := s.hopperFurnace(r, pos)
	if !ok {
		return
	}
	n := 0
	for _, f := range [...]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast} {
		if at, ok := s.hopperFurnace(r, furnace.Side(f)); ok && at == furnace {
			n++
		}
	}
	if n >= smeltHoppers {
		s.awardEveryone(protocol.AchievementSmeltEverything)
	}
}

// hopperFurnace is the furnace of the hopper at pos: the one above it while it points at a chest,
// or the one it points at with a chest above. ok is false for any other block and a hopper
// without both.
func (s *Host) hopperFurnace(r *world.Region, pos cube.Pos) (furnace cube.Pos, ok bool) {
	name := func(p cube.Pos) string {
		if b, ok := r.Block(p, 0); ok {
			return s.reg.Blocks.Name(b)
		}
		return ""
	}
	b, ok := r.Block(pos, 0)
	if !ok || s.reg.Blocks.Name(b) != blockname.Hopper {
		return furnace, false
	}
	facing, _ := s.reg.Blocks.States(b)[statename.FacingDirection].(int32)
	above, front := pos.Side(cube.FaceUp), pos.Side(cube.Face(facing)) //nolint:gosec // 0 to 5
	switch up, to := name(above), name(front); {
	case furnaceBlock(up) && chestBlock(to):
		return above, true
	case furnaceBlock(to) && chestBlock(up):
		return front, true
	}
	return furnace, false
}

// furnaceBlock reports whether the block is a furnace, blast furnace or smoker, lit or not.
func furnaceBlock(name string) bool {
	switch name {
	case blockname.Furnace, blockname.LitFurnace, blockname.BlastFurnace, blockname.LitBlastFurnace, blockname.Smoker, blockname.LitSmoker:
		return true
	}
	return false
}

// chestEnding ends the name of every chest that is not the plain one.
const chestEnding = "_chest"

// chestBlock reports whether the block is a chest of any kind but an ender chest, a barrel or a
// shulker box.
func chestBlock(name string) bool {
	return name == blockname.Chest || name == blockname.Barrel || name != blockname.EnderChest && strings.HasSuffix(name, chestEnding) || isShulkerBox(name)
}

// wallMap is where a wall's map lies in the world.
type wallMap struct {
	// ok is if there is a map and all of it is explored.
	ok bool
	// x and z are its middle, size how many blocks it shows on each side.
	x, z, size int32
}

// tile is the map's place, with ok clear while any of it is unexplored. Once it was found
// explored that is kept, as BDS.
func (d *mapData) tile() wallMap {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.explored {
		for _, v := range d.pixels {
			if v == 0 {
				return wallMap{}
			}
		}
		d.explored, d.dirty = true, true
	}
	return wallMap{ok: true, x: d.x, z: d.z, size: mapSize << d.scale}
}

// beside reports whether the map o shows what lies dx maps east and dz maps south of t, at the
// same scale.
func (t wallMap) beside(o wallMap, dx, dz int32) bool {
	return t.ok && o.ok && o.size == t.size && o.x == t.x+dx*t.size && o.z == t.z+dz*t.size
}

// awardMapRoom awards the player, who just put an item in the frame at pos, the achievement for a
// wall of mapWallSide by mapWallSide explored maps that show one stretch of the world. Runs: the
// player's region.
func (p *Player) awardMapRoom(r *world.Region, pos cube.Pos) {
	f, ok := FrameAt(r, pos)
	if !ok || !f.item.IsMap() {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	// right is a step to the right for one who looks at the wall.
	var right cube.Pos
	switch facing, _ := p.s.reg.Blocks.States(block)[statename.FacingDirection].(int32); cube.Face(facing) { //nolint:gosec // 0 to 5
	case cube.FaceNorth:
		right[0] = -1
	case cube.FaceSouth:
		right[0] = 1
	case cube.FaceWest:
		right[2] = 1
	case cube.FaceEast:
		right[2] = -1
	default:
		return
	}
	var frames [mapWallSpan][mapWallSpan]int64
	n := 0
	for row := range frames {
		for col := range frames[row] {
			k := col - mapWallReach
			frames[row][col] = -1
			if o, ok := FrameAt(r, pos.Add(cube.Pos{right[0] * k, mapWallReach - row, right[2] * k})); ok && o.item.IsMap() {
				frames[row][col] = mapID(o.item)
				n++
			}
		}
	}
	if n < mapWallSide*mapWallSide {
		return
	}
	var wall [mapWallSpan][mapWallSpan]wallMap
	for row := range frames {
		for col, id := range frames[row] {
			if d := p.s.mapByID(id); d != nil {
				wall[row][col] = d.tile()
			}
		}
	}
	if mapWall(&wall) {
		p.awardAchievement(protocol.AchievementMapRoom)
	}
}

// mapWall reports whether mapWallSide by mapWallSide of the maps join up, north up.
func mapWall(wall *[mapWallSpan][mapWallSpan]wallMap) bool {
	for row := range mapWallSpan - mapWallSide + 1 {
		for col := range mapWallSpan - mapWallSide + 1 {
			if mapWallAt(wall, row, col) {
				return true
			}
		}
	}
	return false
}

// mapWallAt is mapWall for the maps whose top left one is in row and col.
func mapWallAt(wall *[mapWallSpan][mapWallSpan]wallMap, row, col int) bool {
	first := wall[row][col]
	for dz := range mapWallSide {
		for dx := range mapWallSide {
			if !first.beside(wall[row+dz][col+dx], int32(dx), int32(dz)) { //nolint:gosec // 0 to 2
				return false
			}
		}
	}
	return true
}
