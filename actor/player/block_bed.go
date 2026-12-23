package player

import (
	"maps"
	"math"
	"sync/atomic"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Beds and straw beds as BDS 1.26.60 runs them (the bed and straw bed blocks and items,
// sleeping and getting up, the sleep counter and the server's sleep manager). The research
// note is private.
const (
	bedColorTag    = "color"
	bedPortalReach = 3
	// A player may sleep in a bed within bedReachSide blocks on x and z, bedReachUp on y.
	bedReachSide = 3
	bedReachUp   = 4
	// bedBlast is the explosion of a bed used outside the overworld.
	bedBlast = 5
	// The height a sleeper lies at above the bed's block, a bed and a straw bed.
	bedSleepHeight   = 0.90625
	strawSleepHeight = 0.59375
	// sleepFull is the sleep counter of a player who has slept long enough; a woken player's
	// counter runs on to sleepWake and then clears.
	sleepFull = 100
	sleepWake = 110
	// playerFlagSleep is the player flags bit of a sleeper.
	playerFlagSleep = 1
	// minSkyDarken is how dark the sky must be to sleep: night, or a thunderstorm.
	minSkyDarken = 4
	// dayTicks is the length of a day.
	dayTicks = 24000
	// enchantRespiration on what it wears lets a player sleep in a bed under water, as do
	// Water Breathing and Conduit Power.
	enchantRespiration = int16(6)
)

// standUpSpots are where BDS looks for somewhere to get up, from the bed's head, for a bed
// facing south: one side, then round the foot to the other, then on top. standUpOther is
// the same starting on the other side, for a sleeper lying that way.
var (
	standUpSpots = [12]cube.Pos{
		{1, 0, 0}, {1, 0, 1}, {1, 0, 2}, {0, 0, 2}, {-1, 0, 2}, {-1, 0, 1},
		{-1, 0, 0}, {-1, 0, -1}, {0, 0, -1}, {1, 0, -1}, {0, 1, 0}, {0, 1, 1},
	}
	standUpOther = [12]cube.Pos{
		{-1, 0, 0}, {-1, 0, 1}, {-1, 0, 2}, {0, 0, 2}, {1, 0, 2}, {1, 0, 1},
		{1, 0, 0}, {1, 0, -1}, {0, 0, -1}, {-1, 0, -1}, {0, 1, 0}, {0, 1, 1},
	}
	// standUpTurn is how BDS turns the spots for the bed's facing.
	standUpTurn = [4]uint8{2, 3, 0, 1}
	// bedYaw is the way a sleeper's body lies for each facing (BDS's table).
	bedYaw = [4]float32{0, 90, -180, -90}
	// dangerousToStand are blocks a sleeper does not choose to get up on or in when anywhere
	// else will do.
	dangerousToStand = map[string]bool{
		blockname.WitherRose: true, blockname.Fire: true, blockname.SoulFire: true, blockname.Magma: true,
		blockname.Campfire: true, blockname.SoulCampfire: true, blockname.Cactus: true,
		blockname.SweetBerryBush: true,
	}
)

// bedEntity is a bed's block entity: its colour. The client draws nothing for a bed
// without one.
type bedEntity struct {
	saved map[string]any
	color uint8
	// pet is the pet that claimed the bed to sleep on (mob_petsleep.go), NoID for none. Pets
	// claim it in the think phase, so it is atomic. BDS does not save it.
	pet atomic.Int64
}

// newBedEntity is a bed's block entity with no pet on it.
func newBedEntity() *bedEntity {
	e := &bedEntity{}
	e.pet.Store(int64(behavior.NoID))
	return e
}

// SaveData is what BDS saves of a bed.
func (e *bedEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityBed
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[bedColorTag] = e.color
	return m
}

// NetworkData is the same: BDS sends a bed as it saves it.
func (e *bedEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// loadBed brings back a saved bed.
func loadBed(saved map[string]any) *bedEntity {
	e := newBedEntity()
	e.saved = maps.Clone(saved)
	e.color, _ = saved[bedColorTag].(uint8)
	delete(e.saved, bedColorTag)
	return e
}

// BedColor is the colour of the bed at pos, 0 (white) if there is none. Runs: owner of the
// region.
func BedColor(r *world.Region, pos cube.Pos) uint8 {
	if be, ok := r.BlockEntity(pos); ok {
		if b, isBed := be.(*bedEntity); isBed {
			return b.color
		}
	}
	return 0
}

// bedDrops gives a dropped bed the colour of the bed it came from.
func bedDrops(r *world.Region, pos cube.Pos, items []ItemStack) []ItemStack {
	for i := range items {
		if items[i].Name == blockuse.Bed {
			items[i].Meta = int16(BedColor(r, pos))
		}
	}
	return items
}

// blockEntityDrops adds what a block's block entity gives what it drops: a shulker box's
// items, a bed's colour, a banner's patterns. Call it before the block goes.
func (s *Host) blockEntityDrops(r *world.Region, pos cube.Pos, items []ItemStack) []ItemStack {
	return decoratedPotDrops(r, pos, s.composterDrops(r, pos, bannerDrops(r, pos, bedDrops(r, pos, s.shulkerDrops(r, pos, items)))))
}

// isBedItem reports whether an item places a bed.
func isBedItem(name string) bool { return name == blockuse.Bed || name == blockuse.StrawBed }

// placeBed is BedItem's useOn: the bed goes where a block would, else once more a block
// further for a click on a side.
func (p *Player) placeBed(r *world.Region, clicked cube.Pos, face int32, held ItemStack) bool {
	block, ok := p.s.reg.Blocks.Block(held.Name)
	if !ok {
		return false
	}
	pos := clicked.Side(cube.Face(face))
	if b, isB := r.Block(clicked, 0); isB && p.s.game.replaceable(p, r, clicked, b, block) {
		pos = clicked
	}
	if p.tryBed(r, clicked, pos, block, held) {
		return true
	}
	if f := cube.Face(face); f != cube.FaceUp && f != cube.FaceDown {
		return p.tryBed(r, clicked, pos.Side(f), block, held)
	}
	return false
}

// tryBed is BedItem's placing at one foot position: the head goes the way the
// player looks, both halves must be free and held from below, and no end portal may be near.
// Unlike a block, nothing checks for entities in the way: BDS places a bed over the placer.
func (p *Player) tryBed(r *world.Region, clicked, foot cube.Pos, block uint32, held ItemStack) bool {
	if !p.inReach(clicked) {
		return false
	}
	blocks := p.s.reg.Blocks
	facing := direction.FromYaw(p.entity.Rotation().Yaw)
	head := foot.Side(facing.Face())
	footState := blockuse.BedSet(blocks, blockuse.BedWithFacing(blocks, block, facing), blockuse.BedHead, false)
	headState := blockuse.BedSet(blocks, footState, blockuse.BedHead, true)
	if !p.bedFits(r, foot, head, block) || p.endPortalNear(r, foot) {
		// The client may have shown the bed: both halves go back to what the server has.
		p.sendBlock(r, foot)
		p.sendBlock(r, head)
		return false
	}
	if g := p.s.game; g.placeEv.Has() {
		e := BlockPlaceEvent{Player: p, Pos: foot, Block: footState}
		g.placeEv.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	if !r.SetBlock(foot, 0, footState) {
		return false
	}
	r.SetBlock(head, 0, headState)
	if blocks.Name(block) == blockuse.Bed {
		colourBed(r, uint8(held.Meta&0xf), foot, head) //nolint:gosec // masked to a colour
	}
	r.UpdateNeighbours(foot)
	r.UpdateNeighbours(head)
	playSound(r, head, p.s.blockSound(packet.SoundEventPlace, blockCenter(head), headState), nil)
	if !p.creative() {
		p.useHeld()
	}
	return true
}

// bedFits reports whether both halves of a bed may go at foot and head: each can be built
// over, holds no lava, and stands on a block whose top gives any hold (not a dirt path,
// farmland or a bottom slab).
func (p *Player) bedFits(r *world.Region, foot, head cube.Pos, block uint32) bool {
	blocks := p.s.reg.Blocks
	for _, at := range [...]cube.Pos{foot, head} {
		b, ok := r.Block(at, 0)
		if !ok || !p.s.game.replaceable(p, r, at, b, block) || blocks.Properties(b).Material == registry.MaterialLava {
			return false
		}
		under, okUnder := r.Block(at.Side(cube.FaceDown), 0)
		if !okUnder || !p.s.attach.Holds(under, cube.FaceUp, attach.Any) {
			return false
		}
	}
	return true
}

// isEndPortalName reports whether name is an end portal or its frame, which a sleeper is kept
// away from.
func isEndPortalName(name string) bool {
	return name == blockname.EndPortal || name == blockname.EndPortalFrame
}

// endPortalNear reports an end portal or frame in the column within bedPortalReach of foot.
func (p *Player) endPortalNear(r *world.Region, foot cube.Pos) bool {
	blocks := p.s.reg.Blocks
	for y := foot[1] - bedPortalReach; y <= foot[1]+bedPortalReach; y++ {
		if b, ok := r.Block(cube.Pos{foot[0], y, foot[2]}, 0); ok {
			if isEndPortalName(blocks.Name(b)) {
				return true
			}
		}
	}
	return false
}

// colourBed sets the colour of the bed block entities at both halves and sends them.
func colourBed(r *world.Region, color uint8, halves ...cube.Pos) {
	for _, at := range halves {
		if be, ok := r.BlockEntity(at); ok {
			if b, isBed := be.(*bedEntity); isBed {
				b.color = color
				r.SaveBlockEntity(at)
				r.SendBlockEntity(at)
			}
		}
	}
}

// useBed is BDS's BedBlock use: sleep in the overworld; anywhere
// else a bed explodes and a straw bed falls apart, if respawn blocks explode.
func (p *Player) useBed(r *world.Region, u *BlockUse) bool {
	blocks := p.s.reg.Blocks
	head, ok := blockuse.BedHeadPos(blocks, r, u.Pos, u.Block)
	if !ok {
		return true
	}
	if r.Dimension() == p.s.overworld {
		p.trySleep(r, head, blocks.Name(u.Block) == blockuse.Bed)
		return true
	}
	if !p.s.rules().RespawnBlocksExplode {
		return true
	}
	headBlock, _ := r.Block(head, 0)
	foot := blockuse.BedOther(blocks, head, headBlock)
	if blocks.Name(u.Block) == blockuse.StrawBed {
		p.s.FallBlock(r, head, headBlock)
		if b, isB := r.Block(foot, 0); isB && blocks.Name(b) == blockuse.StrawBed {
			p.s.FallBlock(r, foot, b)
		}
		return true
	}
	air := blocks.Air()
	r.SetBlock(head, 0, air)
	at := blockVec(head).Add(mgl32.Vec3{0.5, 0.5, 0.5})
	if b, isB := r.Block(foot, 0); isB && blocks.Name(b) == blockuse.Bed {
		r.SetBlock(foot, 0, air)
		at = at.Add(blockVec(foot).Add(mgl32.Vec3{0.5, 0.5, 0.5})).Mul(0.5)
	}
	x := NewExplosion(at, bedBlast)
	x.Fire, x.MaxResistance = true, math.MaxFloat32
	x.Kind, x.FromBlock, x.Block, x.BlockPos, x.Attacker = ExplosionBed, true, headBlock, head, p
	p.s.Explode(r, x)
	return true
}

// The keys BDS saves a player's respawn point under.
const (
	spawnX, spawnY, spawnZ   = "SpawnX", "SpawnY", "SpawnZ"
	spawnBlockX, spawnBlockY = "SpawnBlockPositionX", "SpawnBlockPositionY"
	spawnBlockZ, spawnDimTag = "SpawnBlockPositionZ", "SpawnDimension"
	spawnForcedTag           = "SpawnForced"
	// bedX, bedY and bedZ are the bed's keys in players saved before SpawnBlockPosition.
	bedX, bedY, bedZ       = "BedPositionX", "BedPositionY", "BedPositionZ"
	unsetSpawn       int32 = math.MinInt32
)

// setBedSpawn makes the bed with its head at head the player's respawn point. False if it
// already was. Where the player stands is kept every time (floored, feet rounded up), even
// for the same bed, as BDS's setSpawnPoint writes SpawnX/Y/Z on every call and
// only reports whether the block changed: a respawn first shows the top of that column, so
// a tower where the player stood shows it on the tower.
func (p *Player) setBedSpawn(head cube.Pos) bool {
	same := p.spawn.set && p.spawn.dim == spawnOverworld && p.spawn.pos == head
	feet := p.feet()
	stand := cube.Pos{int(math.Floor(float64(feet[0]))), int(math.Ceil(float64(feet[1]))), int(math.Floor(float64(feet[2])))}
	next := spawnPointState{set: true, pos: head, stand: stand, dim: spawnOverworld}
	if same {
		moved := p.spawn != next
		p.spawn = next
		if moved {
			p.sendSpawnPoint(true)
		}
		return false
	}
	if !p.spawnSet(next) {
		return false
	}
	p.sendSpawnPoint(true)
	return true
}

// The dimensions a respawn point is kept in (BDS's SpawnDimension).
const (
	spawnOverworld int32 = 0
	spawnNether    int32 = 1
	spawnEnd       int32 = 2
)

// spawnPointState is a player's own respawn point: a bed in the overworld, a respawn anchor in
// the Nether or a forced point anywhere. pos is the block (SpawnBlockPosition), noSpawnBlock for
// a forced point; stand is where the player stood when it was set, or the forced point
// (SpawnX/Y/Z).
type spawnPointState struct {
	set        bool
	pos, stand cube.Pos
	dim        int32
}

// savedPos reads three saved coordinates; false when one is missing or they are unset.
func savedPos(data map[string]any, kx, ky, kz string) (cube.Pos, bool) {
	x, okX := data[kx].(int32)
	y, okY := data[ky].(int32)
	z, okZ := data[kz].(int32)
	if !okX || !okY || !okZ || x == unsetSpawn {
		return cube.Pos{}, false
	}
	return cube.Pos{int(x), int(y), int(z)}, true
}

// loadSpawn reads the respawn point BDS saved. Like BDS, a player saved by an older version
// with only BedPositionX/Y/Z has its bed in the overworld, and a point saved with no block is a
// forced one.
func (p *Player) loadSpawn(data map[string]any) {
	block, hasBlock := savedPos(data, spawnBlockX, spawnBlockY, spawnBlockZ)
	if _, saved := data[spawnBlockX]; !saved {
		block, hasBlock = savedPos(data, bedX, bedY, bedZ)
	}
	if forced, _ := data[spawnForcedTag].(uint8); forced != 0 {
		hasBlock = false
	}
	stand, hasStand := savedPos(data, spawnX, spawnY, spawnZ)
	dim, hasDim := data[spawnDimTag].(int32)
	switch {
	case hasBlock && !hasStand:
		stand = block
	case !hasBlock && (!hasStand || !hasDim || dim < spawnOverworld || dim > spawnEnd):
		return
	case !hasBlock:
		block = noSpawnBlock
	}
	p.spawn = spawnPointState{set: true, pos: block, stand: stand, dim: dim}
}

// saveSpawn writes the respawn point where BDS keeps it.
func (p *Player) saveSpawn(data map[string]any) {
	if !p.spawn.set {
		for _, k := range [...]string{spawnX, spawnY, spawnZ, spawnBlockX, spawnBlockY, spawnBlockZ} {
			data[k] = unsetSpawn
		}
		return
	}
	x, y, z := int32(p.spawn.pos[0]), int32(p.spawn.pos[1]), int32(p.spawn.pos[2])          //nolint:gosec // block coordinates fit int32
	sx, sy, sz := int32(p.spawn.stand[0]), int32(p.spawn.stand[1]), int32(p.spawn.stand[2]) //nolint:gosec // block coordinates fit int32
	data[spawnX], data[spawnY], data[spawnZ] = sx, sy, sz
	data[spawnBlockX], data[spawnBlockY], data[spawnBlockZ] = x, y, z
	data[spawnDimTag] = p.spawn.dim
	data[spawnForcedTag] = uint8(0)
}

// bedRespawn is where a dead player comes back at its bed: around the place saved with it (see
// bedBase). False if it has no bed or the bed is gone, which forgets it. A bed with no room to
// get up beside it is kept, as BDS keeps it. The place is then checked as BDS checks any
// respawn point (see bedSearch).
func (p *Player) bedRespawn(r *world.Region) (mgl32.Vec3, bool) {
	if !p.spawn.set || p.spawn.forced() || p.spawn.dim != spawnOverworld || r == nil || r.Dimension() != p.s.overworld {
		return mgl32.Vec3{}, false
	}
	b, ok := r.Block(p.spawn.pos, 0)
	if !ok {
		return mgl32.Vec3{}, false
	}
	if !blockuse.IsBed(p.s.reg.Blocks, b) {
		p.forgetSpawn(msgBedNotValid)
		return mgl32.Vec3{}, false
	}
	return p.bedSearch(r, p.bedBase(r)), true
}

// bedBase is the place the respawn check of a bed starts from. As BDS, it is the place saved
// when the spawn was set, as it is: blocks built there since are climbed by the check (a tower
// there puts the player on top of it) before any search to the side. Only a saved place that
// is the bed block itself (a point saved without one) gets a place to get up beside the bed,
// or with no room there the block above the bed, and that place is saved in its stead.
func (p *Player) bedBase(r *world.Region) cube.Pos {
	if p.spawn.stand != p.spawn.pos {
		return p.spawn.stand
	}
	at, found := p.s.standUpSpot(r, p.spawn.pos, nil)
	if !found {
		at = p.spawn.pos.Add(cube.Pos{0, 1, 0})
	}
	p.spawn.stand = at
	return at
}

// bedSearch is where BDS respawns a player whose bed gave base (see bedBase). BDS checks
// base like any respawn point: its own column first, then the climbing search within 16
// blocks of it, then base as it is. So a place to get up in leaves (BDS lets the spot above
// the bed be leaves) is left for any column within 16 blocks that does not stand on leaves.
// The climbing search keeps the height of the place it found and does not move the player
// down onto the ground under it, so over a block far below the player falls. Eye position.
func (p *Player) bedSearch(r *world.Region, base cube.Pos) mgl32.Vec3 {
	q := respawnSearch{s: p.s, r: r, spawn: base,
		raise: p.GameMode() == GameModeSurvival && !p.Flying() && p.s.rules().SpawnRadius != 0}
	if pos, ok := q.fallback(); ok {
		base = pos
	}
	return positionIn(base)
}
