package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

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
