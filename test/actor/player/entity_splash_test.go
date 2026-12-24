package player_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestSplash drops things that are no mobs into a pool from 7 blocks above and checks the one splash each makes, and that what appears under water makes none: how far
// its middle is above the water's block and how loud it is, as measured on BDS 1.26.70.
func TestSplash(t *testing.T) {
	t.Parallel()
	const drop = 7 // BDS's height
	for _, c := range []struct {
		name string
		// spawn makes it with its feet at feet.
		spawn func(w *playertest.World, feet mgl32.Vec3)
		// drop is how far above the water it starts, and above and data are BDS's.
		drop  int
		above float32
		data  int32
	}{
		{"item", func(w *playertest.World, feet mgl32.Vec3) {
			w.Drop(player.ItemStack{Name: itemname.Beef, Count: 1}, feet.Add(mgl32.Vec3{0, player.ItemHalfSize, 0}), mgl32.Vec3{0, 0.2, 0})
		}, drop, -0.0492, 2203011},
		{"tnt", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnTNT(w.Dim, feet, 200, nil)
		}, drop, -0.380714, 2290447},
		{"sand", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnFallingBlock(w.Dim, feet.Add(mgl32.Vec3{0, 0.5, 0}), mustBlock(t, w, blockname.Sand))
		}, drop, 0.074417, 2230645},
		{"boat", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnBoat(w.Dim, 0, false, feet.Sub(mgl32.Vec3{0, vehicle.BoatOffset, 0}), 0) // BDS summons a boat by its middle
		}, drop, -0.424564, 2186032},
		{"minecart", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnMinecart(w.Dim, entityname.Minecart, feet.Add(mgl32.Vec3{0, vehicle.CartOffset, 0}))
		}, drop, -0.25, 2550136},
		{"boat under water", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnBoat(w.Dim, 0, false, feet, 0)
		}, -2, 0, 0},
		{"tnt under water", func(w *playertest.World, feet mgl32.Vec3) {
			w.Host.SpawnTNT(w.Dim, feet, 200, nil)
		}, -2, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, floor := playertest.OpenPool(t)
			log := &regiontest.PacketLog{}
			v := w.Dim.AddViewer(log.Add, func() {})
			defer v.Close()
			v.Move(world.ChunkPos(8, 8), 2)
			regiontest.WaitZone(t, v)
			top := floor
			w.Run(func(r *world.Region) {
				for b, _ := r.Block(cube.Pos{6, top, 6}, 0); b != w.Blocks.Air(); b, _ = r.Block(cube.Pos{6, top, 6}, 0) {
					top++
				}
			})
			c.spawn(w, mgl32.Vec3{6.5, float32(top + c.drop), 6.5})
			w.WaitTicks(t, 60)
			var heard []*packet.LevelSoundEvent
			for _, e := range regiontest.Sent[*packet.LevelSoundEvent](log) {
				if e.SoundType == packet.SoundEventSplash {
					heard = append(heard, e)
				}
			}
			if c.data == 0 && len(heard) == 0 {
				return
			}
			if len(heard) != 1 {
				t.Fatalf("%d splashes", len(heard))
			}
			above, data := heard[0].Position[1]-float32(top), heard[0].ExtraData
			if math.Abs(float64(above-c.above)) > 0.0005 || math.Abs(float64(data-c.data)) > 2000 {
				t.Errorf("splash %v above the water with %d, want %v with %d", above, data, c.above, c.data)
			}
		})
	}
}

// mustBlock is the block state of the default state of the block called name.
func mustBlock(t *testing.T, w *playertest.World, name string) uint32 {
	t.Helper()
	b, ok := w.Blocks.Block(name)
	if !ok {
		t.Fatalf("no block %s", name)
	}
	return b
}
