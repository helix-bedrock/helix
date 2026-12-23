package player

import (
	"github.com/helix-bedrock/helix/block/fire"
	"github.com/helix-bedrock/protocol/packet"
)

// SetDifficulty changes the level's difficulty, 0 peaceful to 3 hard, as BDS's /difficulty
// does: every system reads the new one from its next use, every player online is sent it, and
// level.dat keeps it at the next save. Peaceful removes the monsters, each with its next tick. Fire spread follows it too. Safe from any goroutine.
func (s *Host) SetDifficulty(d int32) {
	d = min(max(d, DifficultyPeaceful), DifficultyHard)
	s.difficulty.Store(d)
	if s.fire != nil {
		s.fire.EditRules(func(r *fire.Rules) { r.Difficulty = d })
	}
	s.Broadcast(&packet.SetDifficulty{Difficulty: uint32(d)}) //nolint:gosec // 0 to 3
}
