package player

import (
	"testing"

	"github.com/helix-bedrock/helix/world"
)

// TestFrostWalkSkipsSpectator checks that a spectator's Frost Walker does nothing at all:
// it does not even note the block and ground, as BDS skips it.
func TestFrostWalkSkipsSpectator(t *testing.T) {
	t.Parallel()
	p, d, _ := cartWorld(t, "minecraft:stone", nil)
	p.gameMode = GameModeSpectator
	onRegion(d, func(r *world.Region) {
		p.tickFrostWalk(r)
	})
	if p.frost.seen {
		t.Fatal("a spectator's Frost Walker noted its block")
	}
	p.gameMode = GameModeDefault
	p.s.level.GameMode = GameModeSpectator
	onRegion(d, func(r *world.Region) {
		p.tickFrostWalk(r)
	})
	if p.frost.seen {
		t.Fatal("a default-spectator's Frost Walker noted its block")
	}
}
