package endfight

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/helix/world/generator"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/end"
)

// Respawning the ender dragon, matching BDS's dragon fight: once the dragon was killed,
// four end crystals on the exit portal's bedrock ring, one on each side, start the ritual.
// Their beams point up, the obsidian pillars are blown up and built again one by one
// with new crystals that cannot be hurt, then a new dragon appears above the portal and
// the four crystals blow up. Breaking one of the four stops it.

// The respawn's stages, in BDS's order; respawnNone is no respawn.
const (
	respawnNone = iota
	respawnStart
	respawnPreparing
	respawnPillars
	respawnDragon
)

// The respawn's timing in ticks and its places, as BDS.
const (
	// respawnRingReach is how far from the portal's middle, on each side, the four
	// crystals stand.
	respawnRingReach = 3
	// respawnPrepareTicks is how long the beams point up before the pillars go.
	respawnPrepareTicks = 100
	// respawnPillarTicks is the time each pillar takes; respawnBlowAt and respawnBuildAt
	// are when in it the pillar is blown up and built again.
	respawnPillarTicks = 40
	respawnBlowAt      = 38
	respawnBuildAt     = 39
	// respawnClearReach is how far around a pillar's top the blocks go before it is built
	// again; respawnPillarBlast is the explosion there.
	respawnClearReach  = 10
	respawnPillarBlast = 5
	// respawnDragonTicks is how long the dragon takes to appear after the last pillar.
	respawnDragonTicks = 100
)

// endKeyRespawning is the fight's saved byte, set while a respawn runs.
const endKeyRespawning = "IsRespawning"

// dragonRespawn is the respawn in progress. Guarded by Fight.respawnMu.
type dragonRespawn struct {
	// stage is one of the respawn stages; tick counts the ticks in it from 0.
	stage, tick int32
	// crystals are the four crystals (or more) on the exit portal that started it.
	crystals []player.FoundCrystal
	// pillars are the crystals the respawn built on the pillars, invulnerable until the
	// dragon is back.
	pillars []player.FoundCrystal
}

// spikeSource is the End generator's pillars, for the respawn to build again.
type spikeSource interface {
	SpikeCount() int
	Spike(i int) (blocks []end.PodiumBlock, top [3]int32, crystal [3]float32, ok bool)
}

// The server's End generator must give the pillars: without them the respawn skips
// straight to the new dragon and no pillar is rebuilt.
var _ spikeSource = (*generator.End)(nil)

// respawnOrigin is where the beams point first and the new dragon appears.
var respawnOrigin = protocol.BlockPos{0, dragonSpawnY, 0}

// CrystalPlaced starts the dragon's respawn when the fight's dragon was killed and the
// four crystals stand on the exit portal, matching BDS's check on every crystal placed in
// the End. It looks on the exit portal's region next tick, once the new crystal is in.
// Runs: anywhere.
func (f *Fight) CrystalPlaced() {
	if f.dim == nil {
		return
	}
	f.dim.RunAt(world.ChunkPos(0, 0), f.tryRespawnDragon)
}

// tryRespawnDragon looks for a crystal in the block above the bedrock ring on each of the
// portal's four sides; with all four there it starts the respawn and closes the portal.
// Runs: the region of the End's origin.
func (f *Fight) tryRespawnDragon(r *world.Region) {
	host := f.host()
	if host == nil {
		return
	}
	// The respawn's lock is always taken before the fight'f.
	f.respawnMu.Lock()
	defer f.respawnMu.Unlock()
	if f.respawn.stage != respawnNone {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	fight, data := f.load()
	at, ok := fight[endKeyExitPortal].([]int32)
	if !fightFlag(fight, endKeyDragonKilled) || !ok || len(at) != 3 {
		return
	}
	var found []player.FoundCrystal
	sides := [4][2]int32{{respawnRingReach, 0}, {-respawnRingReach, 0}, {0, respawnRingReach}, {0, -respawnRingReach}}
	for _, d := range sides {
		lo := mgl32.Vec3{float32(at[0] + d[0]), float32(at[1] + 1), float32(at[2] + d[1])}
		n := len(found)
		found = host.EndCrystalsIn(r, found, lo, lo.Add(mgl32.Vec3{1, 1, 1}))
		if len(found) == n {
			f.respawnLost(fight, data)
			return
		}
	}
	f.respawn = dragonRespawn{stage: respawnStart, crystals: dedupeCrystals(found)}
	fight[endKeyRespawning] = byte(1)
	f.save(fight, data)
	if src, ok := f.gen.(exitPortalSource); ok {
		f.placeExitPortal(src.ExitPortal(false), false)
	}
}

// respawnLost reopens the exit portal when a respawn saved as running (the server
// stopped during it) finds its crystals gone. The caller holds mu.
func (f *Fight) respawnLost(fight, data map[string]any) {
	if !fightFlag(fight, endKeyRespawning) {
		return
	}
	delete(fight, endKeyRespawning)
	f.save(fight, data)
	if src, ok := f.gen.(exitPortalSource); ok {
		f.placeExitPortal(src.ExitPortal(true), false)
	}
}

// dedupeCrystals drops crystals found twice.
func dedupeCrystals(list []player.FoundCrystal) []player.FoundCrystal {
	out := list[:0]
	for _, c := range list {
		dup := false
		for _, o := range out {
			dup = dup || o.ID == c.ID
		}
		if !dup {
			out = append(out, c)
		}
	}
	return out
}

// CrystalHurt stops the respawn when one of its four crystals is broken, as BDS does:
// the pillar crystals can be hurt again and the exit portal opens. A crystal the respawn built is
// told to the dragon, with the player by who broke it, nil for none. Runs: owner of r, the crystal's.
func (f *Fight) CrystalHurt(r *world.Region, broken player.FoundCrystal, by *player.Player) {
	f.respawnMu.Lock()
	if f.respawn.stage == respawnNone {
		_, watched := f.watched[broken.ID]
		delete(f.watched, broken.ID)
		f.respawnMu.Unlock()
		if watched {
			f.dragonLostCrystal(r, broken, by)
		}
		return
	}
	mine := false
	for _, c := range f.respawn.crystals {
		mine = mine || c.ID == broken.ID
	}
	if !mine {
		f.respawnMu.Unlock()
		return
	}
	f.respawn.stage = respawnNone
	f.setRespawnCrystals(f.respawn.pillars, nil)
	f.setRespawnCrystals(f.respawn.crystals, nil)
	f.respawn = dragonRespawn{}
	f.respawnMu.Unlock()

	f.mu.Lock()
	fight, data := f.load()
	delete(fight, endKeyRespawning)
	f.save(fight, data)
	f.mu.Unlock()
	if src, ok := f.gen.(exitPortalSource); ok {
		f.placeExitPortal(src.ExitPortal(true), false)
	}
}

// dragonLostCrystal tells the fight's dragon of a broken crystal.
func (f *Fight) dragonLostCrystal(r *world.Region, broken player.FoundCrystal, by *player.Player) {
	f.mu.Lock()
	fight, _ := f.load()
	id, ok := fight[endKeyDragonUUID].(int64)
	f.mu.Unlock()
	if host := f.host(); ok && host != nil {
		host.DragonLostCrystal(r, id, broken, by)
	}
}

// tickDragonRespawn runs the respawn one tick, matching BDS's stages. Runs: the server's
// global loop.
func (f *Fight) tickDragonRespawn() {
	f.respawnMu.Lock()
	defer f.respawnMu.Unlock()
	rs := &f.respawn
	if rs.stage == respawnNone || f.dim == nil {
		return
	}
	t := rs.tick
	rs.tick++
	switch rs.stage {
	case respawnStart:
		f.setRespawnCrystals(rs.crystals, &respawnOrigin)
		rs.stage, rs.tick, t = respawnPreparing, 1, 0
		fallthrough
	case respawnPreparing:
		if t == 0 || t >= 50 && t <= 52 || t >= 95 {
			f.respawnGrowl()
		}
		if t >= respawnPrepareTicks {
			rs.stage, rs.tick = respawnPillars, 0
		}
	case respawnPillars:
		f.respawnPillar(rs, t)
	case respawnDragon:
		if t == 0 {
			f.setRespawnCrystals(rs.crystals, &respawnOrigin)
		}
		if t >= 1 && t <= 4 || t >= 80 && t < respawnDragonTicks {
			f.respawnGrowl()
		}
		if t >= respawnDragonTicks {
			f.respawnDone(rs)
		}
	}
}

// respawnPillar is the pillars stage at tick t: every respawnPillarTicks the beams turn to
// the next pillar, which is blown up and built again with a new crystal.
func (f *Fight) respawnPillar(rs *dragonRespawn, t int32) {
	src, ok := f.gen.(spikeSource)
	if !ok {
		rs.stage, rs.tick = respawnDragon, 0
		return
	}
	i, step := int(t/respawnPillarTicks), t%respawnPillarTicks
	if i >= src.SpikeCount() {
		if step == 0 {
			rs.stage, rs.tick = respawnDragon, 0
		}
		return
	}
	if step != 0 && step != respawnBlowAt && step != respawnBuildAt {
		return
	}
	blocks, top, feet, ok := src.Spike(i)
	if !ok {
		return
	}
	switch step {
	case 0:
		beam := protocol.BlockPos{top[0], top[1] + 1, top[2]}
		f.setRespawnCrystals(rs.crystals, &beam)
	case respawnBlowAt:
		f.clearAround(top)
		host := f.host()
		f.dim.RunAt(world.ChunkPos(top[0], top[2]), func(r *world.Region) {
			if host != nil {
				host.ExplodeAt(r, mgl32.Vec3{float32(top[0]) + 0.5, float32(top[1]), float32(top[2]) + 0.5}, respawnPillarBlast)
			}
		})
	case respawnBuildAt:
		f.setEndBlocks(blocks)
		host := f.host()
		f.dim.RunAt(world.ChunkPos(top[0], top[2]), func(r *world.Region) {
			if host == nil {
				return
			}
			c := host.SpawnRespawnCrystal(r, mgl32.Vec3{feet[0], feet[1], feet[2]}, respawnOrigin)
			f.respawnMu.Lock()
			if f.respawn.stage != respawnNone {
				f.respawn.pillars = append(f.respawn.pillars, c)
			}
			f.respawnMu.Unlock()
		})
	}
}

// respawnDone ends the respawn: a new dragon above the portal, the pillar crystals can be
// hurt again and the four crystals blow up. The caller holds respawnMu.
func (f *Fight) respawnDone(rs *dragonRespawn) {
	f.setRespawnCrystals(rs.pillars, nil)
	f.watched = map[int64]struct{}{}
	for _, c := range rs.pillars {
		f.watched[c.ID] = struct{}{}
	}
	host := f.host()
	for _, c := range rs.crystals {
		f.dim.RunAt(crystalChunk(c), func(r *world.Region) {
			if host != nil {
				host.BlowEndCrystal(r, c.ID, c.Pos)
			}
		})
	}
	*rs = dragonRespawn{}

	f.mu.Lock()
	fight, data := f.load()
	delete(fight, endKeyRespawning)
	fight[endKeyDragonKilled], fight[endKeyDragonSpawned] = byte(0), byte(0)
	f.save(fight, data)
	f.spawnDragon(fight, data)
	f.mu.Unlock()
	f.holdDragonArea()
	if host != nil {
		host.AwardDragonRespawn()
	}
}

// setRespawnCrystals points the beams of list to target (nil for none) and makes them
// vulnerable, each on its own region.
func (f *Fight) setRespawnCrystals(list []player.FoundCrystal, target *protocol.BlockPos) {
	host := f.host()
	if host == nil {
		return
	}
	var at *protocol.BlockPos
	if target != nil {
		v := *target
		at = &v
	}
	for _, c := range list {
		f.dim.RunAt(crystalChunk(c), func(r *world.Region) {
			host.SetEndCrystalState(r, c.ID, c.Pos, at, false)
		})
	}
}

// respawnGrowl plays the dragon's growl at the origin.
func (f *Fight) respawnGrowl() {
	host := f.host()
	if host == nil {
		return
	}
	at := mgl32.Vec3{float32(respawnOrigin[0]), float32(respawnOrigin[1]), float32(respawnOrigin[2])}
	f.dim.RunIfLoaded(world.ChunkPos(0, 0), func(r *world.Region) { host.DragonGrowl(r, at) })
}

// clearAround removes every block within respawnClearReach of top on each axis, with no
// drops, before a pillar is built again.
func (f *Fight) clearAround(top [3]int32) {
	air := f.reg.Blocks.Air()
	var blocks []end.PodiumBlock
	for x := top[0] - respawnClearReach; x <= top[0]+respawnClearReach; x++ {
		for y := top[1] - respawnClearReach; y <= top[1]+respawnClearReach; y++ {
			for z := top[2] - respawnClearReach; z <= top[2]+respawnClearReach; z++ {
				blocks = append(blocks, end.PodiumBlock{X: x, Y: y, Z: z, ID: air})
			}
		}
	}
	f.setEndBlocks(blocks)
}

// setEndBlocks sets blocks in the End, each chunk's on the region that owns it, in order.
func (f *Fight) setEndBlocks(blocks []end.PodiumBlock) {
	byChunk := map[[2]int32][]end.PodiumBlock{}
	var order [][2]int32
	for _, b := range blocks {
		k := [2]int32{b.X >> 4, b.Z >> 4}
		if _, ok := byChunk[k]; !ok {
			order = append(order, k)
		}
		byChunk[k] = append(byChunk[k], b)
	}
	for _, k := range order {
		list := byChunk[k]
		f.dim.RunAt(world.ChunkPos(list[0].X, list[0].Z), func(r *world.Region) {
			for _, b := range list {
				pos := cube.Pos{int(b.X), int(b.Y), int(b.Z)}
				if old, _ := r.Block(pos, 0); old == b.ID {
					continue
				}
				if r.SetBlock(pos, 0, b.ID) {
					r.UpdateNeighbours(pos)
				}
			}
		})
	}
}

// Tick is the fight's work every tick: the dragon's respawn, the exit portal check, then a
// dragon waiting for its mob event. Runs: the server's global loop.
func (f *Fight) Tick() {
	f.tickDragonRespawn()
	f.checkExitPortal()
	f.checkDragonWaits()
}

// crystalChunk is the chunk a crystal stands in.
func crystalChunk(c player.FoundCrystal) mcdb.ChunkPos {
	return world.ChunkPos(int32(math.Floor(float64(c.Pos[0]))), int32(math.Floor(float64(c.Pos[2]))))
}
