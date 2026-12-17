package player

import (
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// SpawnPoint is a player's own respawn point: a bed in the overworld or a respawn anchor in the
// Nether. A respawn there needs the bed, or a charged anchor, to be there still; else the
// player is told so and respawns at the world's spawn.
type SpawnPoint struct {
	// Block is the bed's head or the anchor.
	Block cube.Pos
	// Stand is where the player stood when it was set, where a respawn looks first.
	Stand cube.Pos
	// Nether marks an anchor's, in the Nether; else it is a bed's, in the overworld.
	Nether bool
}

// SpawnPoint is the player's own respawn point; false for none: it respawns at the world's
// spawn. Runs: the player's region.
func (p *Player) SpawnPoint() (SpawnPoint, bool) {
	if !p.spawn.set {
		return SpawnPoint{}, false
	}
	return SpawnPoint{Block: p.spawn.pos, Stand: p.spawn.stand, Nether: p.spawn.dim == spawnNether}, true
}

// SetSpawnPoint makes sp the player's respawn point, as sleeping in a bed or using an anchor
// does but with no message or sound; no SpawnSetEvent fires. Runs: the player's region.
func (p *Player) SetSpawnPoint(sp SpawnPoint) {
	dim := spawnOverworld
	if sp.Nether {
		dim = spawnNether
	}
	p.spawn = spawnPointState{set: true, pos: sp.Block, stand: sp.Stand, dim: dim}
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
		e := SpawnSetEvent{Player: p, Spawn: SpawnPoint{Block: next.pos, Stand: next.stand, Nether: next.dim == spawnNether}}
		ev.fire(&e)
		if e.Cancelled() {
			return false
		}
	}
	p.spawn = next
	return true
}

// spawnUnsetDimension is the dimension BDS sends with no respawn point set.
const spawnUnsetDimension int32 = -1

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
