package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestSnifferDigs lets a sniffer catch a scent, walk to a patch of dirt and dig.
func TestSnifferDigs(t *testing.T) {
	t.Parallel()
	w, y := playertest.OpenLine(t, blockname.Dirt, nil)
	w.HostIn.SetUpMobs()
	var o *player.Mob
	var ok bool
	dirt, _ := w.Blocks.Block(blockname.Dirt)
	w.Run(func(r *world.Region) {
		// A flat dirt floor: the world's own is one strip of the block asked for.
		for x := range 16 {
			for z := range 16 {
				r.SetBlock(cube.Pos{x, y, z}, 0, w.Blocks.Air())
				r.SetBlock(cube.Pos{x, y - 1, z}, 0, dirt)
			}
		}
	})
	w.Run(func(*world.Region) {
		o, ok = w.Host.SpawnMobEvent(w.Dim, entityname.Sniffer, mgl32.Vec3{8.5, float32(y), 8.5}, 0, "minecraft:spawn_adult")
	})
	if !ok {
		t.Fatal("no sniffer")
	}
	// The sniffer's own scent timer gives it the dig goal; it then walks to a spot and digs.
	w.Wait(t, func(*world.Region) bool { return playertest.Mob(o).Brain.Flag(behavior.FlagDigging) })
}
