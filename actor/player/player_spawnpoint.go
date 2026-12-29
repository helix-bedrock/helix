package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/respawn"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// SpawnPoint is a player's own respawn point: a bed in the overworld, a respawn anchor in the
// Nether, or a forced point, a place in any dimension with no block behind it, as /spawnpoint
// sets. A respawn at a bed or anchor needs the bed, or a charged anchor, to be there still;
// else the player is told so and respawns at the world's spawn. A forced point always works.
type SpawnPoint struct {
	// Block is the bed's head or the anchor; unused for a forced point.
	Block cube.Pos
	// Stand is where the player stood when it was set, where a respawn looks first; for a
	// forced point, the place itself.
	Stand cube.Pos
	// Dimension is the dimension the point is in; nil is the overworld.
	Dimension *world.Dimension
	// Forced marks a point with no block behind it.
	Forced bool
}

// SpawnPoint is the player's own respawn point; false for none: it respawns at the world's
// spawn. Runs: the player's region.
func (p *Player) SpawnPoint() (SpawnPoint, bool) {
	if !p.spawn.set {
		return SpawnPoint{}, false
	}
	return p.spawnPointOf(p.spawn), true
}

// spawnPointOf is st as plugins see it.
func (p *Player) spawnPointOf(st spawnPointState) SpawnPoint {
	sp := SpawnPoint{Block: st.pos, Stand: st.stand, Dimension: p.s.dimension(mcdb.Dimension(st.dim)), Forced: st.forced()}
	if sp.Forced {
		sp.Block = st.stand
	}
	return sp
}

// SetSpawnPoint makes sp the player's respawn point, as sleeping in a bed, using an anchor or
// /spawnpoint does but with no message or sound; no SpawnSetEvent fires. As BDS, a forced point
// where the player's point already stands changes nothing. Runs: the player's region.
func (p *Player) SetSpawnPoint(sp SpawnPoint) {
	next := spawnPointState{set: true, pos: sp.Block, stand: sp.Stand, dim: spawnOverworld}
	if sp.Dimension != nil {
		next.dim = p.s.dimensionID(sp.Dimension)
	}
	if sp.Forced {
		if p.spawn.set && p.spawn.stand == next.stand && p.spawn.dim == next.dim {
			return
		}
		next.pos = noSpawnBlock
	}
	p.spawn = next
	p.sendSpawnPoint(true)
	p.flush()
}

// ClearSpawnPoint takes the player's own respawn point away: it respawns at the world's spawn.
// Runs: the player's region.
func (p *Player) ClearSpawnPoint() { p.spawn = spawnPointState{} }

// SpawnSetEvent fires when a bed or a respawn anchor is about to become a player's respawn
// point. Cancelled, the player keeps the one it had and is not told. Runs: the player's
// region.
type SpawnSetEvent struct {
	Cancellable
	Player *Player
	Spawn  SpawnPoint
}

// OnSpawnSet listens to players' respawn points being set.
func OnSpawnSet(s *Setup, fn func(e *SpawnSetEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.spawnSetEv, fn, p, opts...)
}

// spawnSet makes next the player's respawn point unless a SpawnSetEvent listener refuses it;
// false if one did.
func (p *Player) spawnSet(next spawnPointState) bool {
	if ev := &p.s.game.spawnSetEv; ev.Has() {
		e := SpawnSetEvent{Player: p, Spawn: p.spawnPointOf(next)}
		ev.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	p.spawn = next
	return true
}

// spawnUnsetDimension is the dimension BDS sends with no respawn point set: the one after the last,
// which is no dimension.
const spawnUnsetDimension = spawnEnd + 1

// noSpawnBlock is the block of a respawn point that has none, as BDS saves it.
var noSpawnBlock = cube.Pos{int(unsetSpawn), int(unsetSpawn), int(unsetSpawn)}

// forced reports whether the point has no block behind it.
func (st spawnPointState) forced() bool { return st.set && st.pos == noSpawnBlock }

// anchored reports whether the point is a respawn anchor's.
func (st spawnPointState) anchored() bool { return st.set && !st.forced() && st.dim == spawnNether }

// respawnDimension is the dimension a dead player comes back in, wherever it died: a forced
// point's own, an anchor's Nether, else the overworld.
func (p *Player) respawnDimension() *world.Dimension {
	if p.spawn.forced() {
		if d := p.s.dimension(mcdb.Dimension(p.spawn.dim)); d != nil {
			return d
		}
	}
	if p.spawn.anchored() && p.s.nether != nil {
		return p.s.nether
	}
	return p.s.overworld
}

// forcedEyes is the forced point as it is: the middle of its block, the feet on its floor.
func (p *Player) forcedEyes() mgl32.Vec3 { return positionIn(p.spawn.stand) }

// forcedRespawn is where a player comes back at its forced point in r, as BDS 1.26.70 does. A
// point above the build height is moved to the top of its column. In the overworld the place is
// then checked like the world spawn's own: lifted out of blocks, and with lava, leaves or
// nothing under it given up for a column within 16 blocks. It is never moved down, so a point
// in the air is fallen from. In the Nether and the End it is taken as it is. Eye position.
func (p *Player) forcedRespawn(r *world.Region) mgl32.Vec3 {
	at := p.spawn.stand
	if r == nil {
		return positionIn(at)
	}
	q := p.s.respawnSearch(r, at)
	q.OnTop = at[1] > r.Dimension().Range().Max()
	if r.Dimension() == p.s.overworld {
		if pos, ok := q.Fallback(); ok {
			at = pos
		}
		return positionIn(at)
	}
	if pos, ok := q.Start(at[0], at[2]); ok {
		at = pos
	}
	return positionIn(at)
}

// respawnSearch is a search for a place to respawn in r around at.
func (s *Host) respawnSearch(r *world.Region, at cube.Pos) respawn.Search {
	return respawn.Search{Blocks: s.reg.Blocks, Region: r, Spawn: at, Roof: r.Dimension() == s.nether,
		Box: func(feet cube.Pos) (lo, hi mgl32.Vec3) { return uprightBox(floorCenter(feet)) }}
}

// worldRespawn is where a player without a bed or anchor respawns: a safe place within the
// spawn radius around the world spawn, as BDS looks for one. Eye position, as worldSpawn.
func (p *Player) worldRespawn(r *world.Region) mgl32.Vec3 {
	eyes, _ := p.worldSpawn()
	if r == nil {
		return eyes
	}
	rng := r.Dimension().Range()
	q := p.s.respawnSearch(r, p.s.WorldSpawn())
	q.OnTop = q.Spawn[1] < rng.Min() || q.Spawn[1] > rng.Max()
	q.Radius = min(max(p.s.rules().SpawnRadius, 0), respawn.RadiusCap)
	q.Raise = p.GameMode() == GameModeSurvival && !p.Flying()
	q.RaiseCells = q.Raise
	pos, ok := cube.Pos{}, false
	if q.Radius > 0 && !p.Flying() {
		pos, ok = q.Find()
	}
	if !ok {
		pos, ok = q.Fallback()
	}
	if ok {
		return positionIn(pos)
	}
	return eyes
}

// WorldSpawn is the world's spawn, where players with no respawn point of their own come back.
// Its Y is outside the build height while the world has not placed it. Safe from any goroutine.
func (s *Host) WorldSpawn() cube.Pos {
	at := s.worldSpawnBlock()
	return cube.Pos{int(at[0]), int(at[1]), int(at[2])}
}

// worldSpawnBlock is WorldSpawn as level.dat keeps it. Safe from any goroutine.
func (s *Host) worldSpawnBlock() [3]int32 {
	if at := s.movedSpawn.Load(); at != nil {
		return *at
	}
	return s.level.Spawn
}

// SetWorldSpawn moves the world's spawn, as BDS's /setworldspawn does: everyone online is told
// and level.dat keeps it at the next save. Y is held inside the overworld's build height, and
// that place is returned. Safe from any goroutine.
func (s *Host) SetWorldSpawn(pos cube.Pos) cube.Pos {
	rng := s.overworld.Range()
	pos[1] = min(max(pos[1], rng.Min()), rng.Max())
	at := blockPos(pos)
	next := [3]int32(at)
	s.movedSpawn.Store(&next)
	s.Broadcast(&packet.SetSpawnPosition{SpawnType: packet.SpawnTypeWorld, Position: at, Dimension: spawnOverworld, SpawnPosition: unsetSpawnPos})
	return pos
}

// AboveTopSolid is the Y above the highest solid block of a column in r, the lowest of the
// world for an empty one. In the Nether it is looked for under the roof. False if the column is
// not loaded in r. Runs: owner of r.
func (s *Host) AboveTopSolid(r *world.Region, x, z int) (int, bool) {
	return respawn.ColumnTop(s.reg.Blocks, r, x, z, r.Dimension() == s.nether, false)
}

// unsetSpawnPos is the position BDS sends for no respawn point, or no block behind it.
var unsetSpawnPos = protocol.BlockPos{unsetSpawn, unsetSpawn, unsetSpawn}

// sendSpawnPoint tells the client the player's own respawn point, as BDS's SetSpawnPosition of
// the player type: where it stood, the dimension and, when withBlock, the bed or anchor (BDS's
// join leaves it out). With none set, the unset position and dimension, as BDS sends them.
func (p *Player) sendSpawnPoint(withBlock bool) {
	pk := &packet.SetSpawnPosition{SpawnType: packet.SpawnTypePlayer, Position: unsetSpawnPos, Dimension: spawnUnsetDimension, SpawnPosition: unsetSpawnPos}
	if p.spawn.set {
		pk.Position, pk.Dimension = blockPos(p.spawn.stand), p.spawn.dim
		if withBlock {
			pk.SpawnPosition = blockPos(p.spawn.pos)
		}
	}
	p.send(pk)
}

// forgetSpawn clears a respawn point whose bed or anchor no longer works, telling the player
// with BDS's message key msg and sending the cleared point, as BDS does.
func (p *Player) forgetSpawn(msg string) {
	p.spawn = spawnPointState{}
	p.tell(msg)
	p.sendSpawnPoint(false)
}

// spawnHoldRadius is how far, in blocks, the chunks around a player's own spawn point are kept
// loaded in X and Z while the player is online, as BDS keeps them: a square of 15 by 15 chunks
// when the point is in the middle of a chunk, loaded but not ticked. The area is declared: a
// chunk of it loads only when something acts on it (world.AreaHold).
const spawnHoldRadius = 112

// tickSpawnHold keeps the chunks around the player's own spawn point (bed, respawn anchor or
// /spawnpoint) loaded, moving the hold when the point changes, whatever changed it: logging
// in with a saved point, sleeping, an anchor, /spawnpoint, or losing the point. A player with
// no point of its own holds nothing. Allocates only when the point changes. Runs: the player's
// region.
func (p *Player) tickSpawnHold() {
	if p.spawnHold != nil && p.spawn == p.spawnHeld {
		return
	}
	if !p.spawn.set {
		p.releaseSpawnHold()
		return
	}
	d := p.s.dimension(mcdb.Dimension(p.spawn.dim))
	if d == nil {
		p.releaseSpawnHold()
		return
	}
	if p.spawnHold != nil && p.spawnHold.Dimension() != d {
		p.releaseSpawnHold()
	}
	if p.spawnHold == nil {
		p.spawnHold = d.NewAreaHold(world.HolderSpawn)
	}
	at := p.spawn.pos
	if p.spawn.forced() {
		at = p.spawn.stand
	}
	p.spawnHold.MoveAround(int32(at[0]), int32(at[2]), spawnHoldRadius)
	p.spawnHeld = p.spawn
}

// releaseSpawnHold lets the chunks around the player's spawn point go, as the player leaves or
// loses its point. A change of dimension keeps them: the point did not move. Runs: the player's
// region, or after it let the player go.
func (p *Player) releaseSpawnHold() {
	if p.spawnHold != nil {
		p.spawnHold.Release()
		p.spawnHold = nil
	}
	p.spawnHeld = spawnPointState{}
}
