package helix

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

// dragonRespawn is the respawn in progress. Guarded by Server.respawnMu.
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

// endCrystalPlaced starts the dragon's respawn when the fight's dragon was killed and the
// four crystals stand on the exit portal, matching BDS's check on every crystal placed in
// the End. It looks on the exit portal's region next tick, once the new crystal is in.
// Runs: anywhere.
func (s *Server) endCrystalPlaced() {
	if s.end == nil {
		return
	}
	s.end.RunAt(world.ChunkPos(0, 0), s.tryRespawnDragon)
}

// tryRespawnDragon looks for a crystal in the block above the bedrock ring on each of the
// portal's four sides; with all four there it starts the respawn and closes the portal.
// Runs: the region of the End's origin.
func (s *Server) tryRespawnDragon(r *world.Region) {
	host := s.Host()
	if host == nil {
		return
	}
	// The respawn's lock is always taken before the fight's.
	s.respawnMu.Lock()
	defer s.respawnMu.Unlock()
	if s.respawn.stage != respawnNone {
		return
	}
	s.dragonFightMu.Lock()
	defer s.dragonFightMu.Unlock()
	fight, data := s.dragonFight()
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
			s.respawnLost(fight, data)
			return
		}
	}
	s.respawn = dragonRespawn{stage: respawnStart, crystals: dedupeCrystals(found)}
	fight[endKeyRespawning] = byte(1)
	s.saveDragonFight(fight, data)
	if src, ok := s.endGen.(exitPortalSource); ok {
		s.placeExitPortal(src.ExitPortal(false), false)
	}
}

// respawnLost reopens the exit portal when a respawn saved as running (the server
// stopped during it) finds its crystals gone. The caller holds dragonFightMu.
func (s *Server) respawnLost(fight, data map[string]any) {
	if !fightFlag(fight, endKeyRespawning) {
		return
	}
	delete(fight, endKeyRespawning)
	s.saveDragonFight(fight, data)
	if src, ok := s.endGen.(exitPortalSource); ok {
		s.placeExitPortal(src.ExitPortal(true), false)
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

// endCrystalGone stops the respawn when one of its four crystals is broken, as BDS does:
// the pillar crystals can be hurt again and the exit portal opens. Runs: anywhere.
func (s *Server) endCrystalGone(id int64) {
	s.respawnMu.Lock()
	if s.respawn.stage == respawnNone {
		s.respawnMu.Unlock()
		return
	}
	mine := false
	for _, c := range s.respawn.crystals {
		mine = mine || c.ID == id
	}
	if !mine {
		s.respawnMu.Unlock()
		return
	}
	s.respawn.stage = respawnNone
	s.setRespawnCrystals(s.respawn.pillars, nil)
	s.setRespawnCrystals(s.respawn.crystals, nil)
	s.respawn = dragonRespawn{}
	s.respawnMu.Unlock()

	s.dragonFightMu.Lock()
	fight, data := s.dragonFight()
	delete(fight, endKeyRespawning)
	s.saveDragonFight(fight, data)
	s.dragonFightMu.Unlock()
	if src, ok := s.endGen.(exitPortalSource); ok {
		s.placeExitPortal(src.ExitPortal(true), false)
	}
}

// tickDragonRespawn runs the respawn one tick, matching BDS's stages. Runs: the server's
// global loop.
func (s *Server) tickDragonRespawn() {
	s.respawnMu.Lock()
	defer s.respawnMu.Unlock()
	rs := &s.respawn
	if rs.stage == respawnNone || s.end == nil {
		return
	}
	t := rs.tick
	rs.tick++
	switch rs.stage {
	case respawnStart:
		s.setRespawnCrystals(rs.crystals, &respawnOrigin)
		rs.stage, rs.tick, t = respawnPreparing, 1, 0
		fallthrough
	case respawnPreparing:
		if t == 0 || t >= 50 && t <= 52 || t >= 95 {
			s.respawnGrowl()
		}
		if t >= respawnPrepareTicks {
			rs.stage, rs.tick = respawnPillars, 0
		}
	case respawnPillars:
		s.respawnPillar(rs, t)
	case respawnDragon:
		if t == 0 {
			s.setRespawnCrystals(rs.crystals, &respawnOrigin)
		}
		if t >= 1 && t <= 4 || t >= 80 && t < respawnDragonTicks {
			s.respawnGrowl()
		}
		if t >= respawnDragonTicks {
			s.respawnDone(rs)
		}
	}
}

// respawnPillar is the pillars stage at tick t: every respawnPillarTicks the beams turn to
// the next pillar, which is blown up and built again with a new crystal.
func (s *Server) respawnPillar(rs *dragonRespawn, t int32) {
	src, ok := s.endGen.(spikeSource)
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
		s.setRespawnCrystals(rs.crystals, &beam)
	case respawnBlowAt:
		s.clearAround(top)
		host := s.Host()
		s.end.RunAt(world.ChunkPos(top[0], top[2]), func(r *world.Region) {
			if host != nil {
				host.ExplodeAt(r, mgl32.Vec3{float32(top[0]) + 0.5, float32(top[1]), float32(top[2]) + 0.5}, respawnPillarBlast)
			}
		})
	case respawnBuildAt:
		s.setEndBlocks(blocks)
		host := s.Host()
		s.end.RunAt(world.ChunkPos(top[0], top[2]), func(r *world.Region) {
			if host == nil {
				return
			}
			c := host.SpawnRespawnCrystal(r, mgl32.Vec3{feet[0], feet[1], feet[2]}, respawnOrigin)
			s.respawnMu.Lock()
			if s.respawn.stage != respawnNone {
				s.respawn.pillars = append(s.respawn.pillars, c)
			}
			s.respawnMu.Unlock()
		})
	}
}

// respawnDone ends the respawn: a new dragon above the portal, the pillar crystals can be
// hurt again and the four crystals blow up. The caller holds respawnMu.
func (s *Server) respawnDone(rs *dragonRespawn) {
	s.setRespawnCrystals(rs.pillars, nil)
	host := s.Host()
	for _, c := range rs.crystals {
		s.end.RunAt(crystalChunk(c), func(r *world.Region) {
			if host != nil {
				host.BlowEndCrystal(r, c.ID, c.Pos)
			}
		})
	}
	*rs = dragonRespawn{}

	s.dragonFightMu.Lock()
	fight, data := s.dragonFight()
	delete(fight, endKeyRespawning)
	fight[endKeyDragonKilled], fight[endKeyDragonSpawned] = byte(0), byte(0)
	s.saveDragonFight(fight, data)
	s.spawnDragon(fight, data)
	s.dragonFightMu.Unlock()
	s.holdDragonArea()
	if host != nil {
		host.AwardDragonRespawn()
	}
}

// setRespawnCrystals points the beams of list to target (nil for none) and makes them
// vulnerable, each on its own region.
func (s *Server) setRespawnCrystals(list []player.FoundCrystal, target *protocol.BlockPos) {
	host := s.Host()
	if host == nil {
		return
	}
	var at *protocol.BlockPos
	if target != nil {
		v := *target
		at = &v
	}
	for _, c := range list {
		s.end.RunAt(crystalChunk(c), func(r *world.Region) {
			host.SetEndCrystalState(r, c.ID, c.Pos, at, false)
		})
	}
}

// respawnGrowl plays the dragon's growl at the origin.
func (s *Server) respawnGrowl() {
	host := s.Host()
	if host == nil {
		return
	}
	at := mgl32.Vec3{float32(respawnOrigin[0]), float32(respawnOrigin[1]), float32(respawnOrigin[2])}
	s.end.RunIfLoaded(world.ChunkPos(0, 0), func(r *world.Region) { host.DragonGrowl(r, at) })
}

// clearAround removes every block within respawnClearReach of top on each axis, with no
// drops, before a pillar is built again.
func (s *Server) clearAround(top [3]int32) {
	air := s.reg.Blocks.Air()
	var blocks []end.PodiumBlock
	for x := top[0] - respawnClearReach; x <= top[0]+respawnClearReach; x++ {
		for y := top[1] - respawnClearReach; y <= top[1]+respawnClearReach; y++ {
			for z := top[2] - respawnClearReach; z <= top[2]+respawnClearReach; z++ {
				blocks = append(blocks, end.PodiumBlock{X: x, Y: y, Z: z, ID: air})
			}
		}
	}
	s.setEndBlocks(blocks)
}

// setEndBlocks sets blocks in the End, each chunk's on the region that owns it, in order.
func (s *Server) setEndBlocks(blocks []end.PodiumBlock) {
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
		s.end.RunAt(world.ChunkPos(list[0].X, list[0].Z), func(r *world.Region) {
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

// globalTick is the server's work every tick on the global goroutine: the plugins'
// scheduled tasks, the dragon's respawn, the exit portal check, then a dragon waiting for its mob event.
func (s *Server) globalTick() {
	s.plugins.scheduler.Tick()
	s.tickDragonRespawn()
	s.checkExitPortal()
	s.checkDragonWaits()
}

// crystalChunk is the chunk a crystal stands in.
func crystalChunk(c player.FoundCrystal) mcdb.ChunkPos {
	return world.ChunkPos(int32(math.Floor(float64(c.Pos[0]))), int32(math.Floor(float64(c.Pos[2]))))
}
