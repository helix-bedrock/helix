package circuit_test

import (
	"fmt"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPistonCarriesItemOnTop pushes and pulls a block with a dropped item lying on it with a
// sticky piston, as measured in BDS 1.26.70: on stone the item rides 1.5 blocks and back; on
// honey, whose shape is narrower, only the first half block and it stays there.
func TestPistonCarriesItemOnTop(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 8, 16), true)
	defer ticket.Release()
	const oy, ox = 100, 8
	run := func(fn func(r *world.Region)) { regiontest.Run(d, mcdb.ChunkPos{}, fn) }
	servertest.WaitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { ok = servertest.SquareLoaded(r, 2) })
		return ok
	})
	cmd := func(f string, a ...any) {
		if o := s.RunCommandAndWait(fmt.Sprintf(f, a...)); o != nil && o.Failed() {
			t.Fatalf("%s: %v", fmt.Sprintf(f, a...), o.Messages())
		}
	}
	lanes := []struct {
		block          string
		z              int
		pushed, pulled float32
	}{
		{"stone", 4, 0, 1.5},
		{"honey_block", 8, 1, 1},
	}
	items := make([]*world.Entity, len(lanes))
	for i, l := range lanes {
		cmd("setblock %d %d %d %s", ox+1, oy, l.z, l.block)
		cmd(`setblock %d %d %d sticky_piston ["facing_direction"=5]`, ox+2, oy, l.z)
		run(func(*world.Region) {
			at := mgl32.Vec3{ox + 1.5, oy + 1.125, float32(l.z) + 0.5}
			items[i] = s.Host().SpawnItem(d, player.ItemStack{Name: "minecraft:emerald", Count: 1}, at, mgl32.Vec3{}).Entity()
		})
	}
	wait := func(n int64) {
		var start int64
		run(func(r *world.Region) { start = r.CurrentTick() })
		servertest.WaitFor(t, "ticks", func() bool {
			var now int64
			run(func(r *world.Region) { now = r.CurrentTick() })
			return now >= start+n
		})
	}
	check := func(what string, want func(i int) float32) {
		for i, l := range lanes {
			var p mgl32.Vec3
			run(func(*world.Region) { p = items[i].Position() })
			if x := p[0] - ox; math.Abs(float64(x-want(i))) > 1e-3 {
				t.Errorf("%s: item on %s at x %v, want %v", what, l.block, x, want(i))
			}
		}
	}
	wait(20)
	for _, l := range lanes {
		cmd("setblock %d %d %d redstone_block", ox+3, oy, l.z)
	}
	wait(12)
	check("pushed", func(i int) float32 { return lanes[i].pushed })
	for _, l := range lanes {
		cmd("setblock %d %d %d air", ox+3, oy, l.z)
	}
	wait(12)
	check("pulled", func(i int) float32 { return lanes[i].pulled })
}
