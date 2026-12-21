package helix

import (
	"sync/atomic"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/worldgen/end"
)

// The exit portal check, as BDS's dragon fight: once the dragon was killed, every
// exitPortalCheckTicks ticks, with a player near the End's origin and the origin's chunks
// loaded, the loaded chunks within exitPortalScanChunks of the origin are searched for an
// end portal block. With none left the exit portal is built again, open.
const (
	// exitPortalCheckTicks is how often the check runs.
	exitPortalCheckTicks = 100
	// exitPortalScanChunks is the reach of the search in chunks on each side of chunk 0, 0.
	exitPortalScanChunks = 8
	// fightPlayerReach is how far from the origin, on every axis, a player keeps the fight
	// awake: from -fightPlayerReach to fightPlayerReach+1.
	fightPlayerReach = 200
)

// exitPortalScan is one check's search over the chunks around the origin. Its fields are
// written by the regions that own the chunks.
type exitPortalScan struct {
	// pending counts the chunks not answered yet, plus one for the poster.
	pending atomic.Int32
	// found is set when an end portal block was seen; unloaded when an origin chunk was
	// missing, which skips the check as BDS does.
	found, unloaded atomic.Bool
}

// checkExitPortal runs the exit portal check every exitPortalCheckTicks ticks. Runs: the
// server's global loop.
func (s *Server) checkExitPortal() {
	s.exitPortalTick++
	if s.exitPortalTick%exitPortalCheckTicks != 0 || s.end == nil || !s.endPodium.Load() {
		return
	}
	if _, ok := s.endGen.(exitPortalSource); !ok || !s.exitPortalWatched() || !s.playerNearEndOrigin() {
		return
	}
	portal, ok := s.reg.Blocks.Block(blockname.EndPortal)
	if !ok {
		return
	}
	scan := &exitPortalScan{}
	scan.pending.Store(1)
	for x := int32(-exitPortalScanChunks); x <= exitPortalScanChunks; x++ {
		for z := int32(-exitPortalScanChunks); z <= exitPortalScanChunks; z++ {
			pos := mcdb.ChunkPos{x, z}
			origin := x >= -1 && x <= 0 && z >= -1 && z <= 0
			scan.pending.Add(1)
			posted := s.end.RunIfLoaded(pos, func(r *world.Region) {
				has, loaded := r.ChunkHasBlock(pos, portal)
				if has {
					scan.found.Store(true)
				}
				if !loaded && origin {
					scan.unloaded.Store(true)
				}
				s.exitPortalScanned(scan)
			})
			if !posted {
				if origin {
					scan.unloaded.Store(true)
				}
				scan.pending.Add(-1)
			}
		}
	}
	s.exitPortalScanned(scan)
}

// exitPortalScanned counts one answer of scan; the last one builds the exit portal again
// when no end portal block was found. Runs: anywhere.
func (s *Server) exitPortalScanned(scan *exitPortalScan) {
	if scan.pending.Add(-1) != 0 {
		return
	}
	if scan.found.Load() || scan.unloaded.Load() || !s.exitPortalWatched() {
		return
	}
	if src, ok := s.endGen.(exitPortalSource); ok {
		s.setExitPortal(src.ExitPortal(true))
	}
}

// setExitPortal writes the exit portal's blocks over what is there, each chunk's on the
// region that owns it, the pillar's chunk first so the torches always have their support.
// Runs: anywhere.
func (s *Server) setExitPortal(blocks []end.PodiumBlock) {
	pillar := world.ChunkPos(0, 0)
	order := []mcdb.ChunkPos{pillar}
	byChunk := map[mcdb.ChunkPos][]end.PodiumBlock{pillar: nil}
	for _, b := range blocks {
		cp := world.ChunkPos(b.X, b.Z)
		if _, ok := byChunk[cp]; !ok {
			order = append(order, cp)
		}
		byChunk[cp] = append(byChunk[cp], b)
	}
	for _, cp := range order {
		s.end.RunAt(cp, func(r *world.Region) { overwriteBlocks(r, byChunk[cp]) })
	}
}

// overwriteBlocks sets the last block blocks gives each place, and lets the neighbours of
// the changed ones update only once all are in, as BDS does for the exit portal: its list
// clears the pillar before building it, and a torch updated in between would pop off.
// Runs: owner of the blocks.
func overwriteBlocks(r *world.Region, blocks []end.PodiumBlock) {
	last := make(map[cube.Pos]uint32, len(blocks))
	for _, b := range blocks {
		last[cube.Pos{int(b.X), int(b.Y), int(b.Z)}] = b.ID
	}
	var changed []cube.Pos
	for _, b := range blocks {
		pos := cube.Pos{int(b.X), int(b.Y), int(b.Z)}
		if last[pos] != b.ID {
			continue
		}
		if old, _ := r.Block(pos, 0); old != b.ID && r.SetBlock(pos, 0, b.ID) {
			changed = append(changed, pos)
		}
	}
	for _, pos := range changed {
		r.UpdateNeighbours(pos)
	}
}

// exitPortalWatched reports whether the fight is in the state where BDS checks the exit
// portal: its dragon was killed and no respawn runs. Runs: anywhere but under respawnMu
// or dragonFightMu.
func (s *Server) exitPortalWatched() bool {
	s.respawnMu.Lock()
	defer s.respawnMu.Unlock()
	if s.respawn.stage != respawnNone {
		return false
	}
	s.dragonFightMu.Lock()
	defer s.dragonFightMu.Unlock()
	fight, _ := s.dragonFight()
	return fightFlag(fight, endKeyDragonKilled) && !fightFlag(fight, endKeyRespawning)
}

// playerNearEndOrigin reports whether a player in the End stands within fightPlayerReach
// of its origin on every axis. Runs: anywhere.
func (s *Server) playerNearEndOrigin() bool {
	host := s.Host()
	if host == nil {
		return false
	}
	for _, p := range host.Online() {
		st := p.State()
		if st.Region == nil || st.Region.Dimension() != s.end {
			continue
		}
		in := true
		for _, v := range st.Position {
			in = in && v >= -fightPlayerReach && v <= fightPlayerReach+1
		}
		if in {
			return true
		}
	}
	return false
}
