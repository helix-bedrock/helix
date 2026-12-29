package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestClearedSpawnPointHasNoDimension checks what the client is told when its bed or anchor no
// longer works: no place, in a dimension past the last one.
func TestClearedSpawnPointHasNoDimension(t *testing.T) {
	p, _ := apiWorld(t, func(*Setup) {})
	var last *packet.SetSpawnPosition
	p.flush, p.unsent = func() {}, func(pk packet.Packet) {
		if s, ok := pk.(*packet.SetSpawnPosition); ok {
			last = s
		}
	}
	p.spawn = spawnPointState{set: true, pos: cube.Pos{1, 2, 3}, stand: cube.Pos{1, 3, 3}, dim: spawnEnd}
	p.forgetSpawn(messagekey.TileBedNotValid)
	if last == nil || last.Position != unsetSpawnPos || last.SpawnPosition != unsetSpawnPos || last.Dimension != 3 {
		t.Errorf("told %+v", last)
	}
}
