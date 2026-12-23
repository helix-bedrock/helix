package player

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
)

// TestItemSlidesPerBlock slides an item along a row of each block and checks the share of
// its horizontal speed one tick keeps, as BDS gives it: friction * 0.98 of the block under
// its feet, times 0.4 on slime or honey it stands on. Honey is a full block high, so an
// item lying on it only touches its cell and is not inside it: no second 0.4. Soul sand
// slows only mobs.
func TestItemSlidesPerBlock(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		keep float64
	}{
		{blockname.Stone, 0.6 * 0.98},
		{blockname.Ice, 0.98 * 0.98},
		{blockname.PackedIce, 0.98 * 0.98},
		{blockname.BlueIce, 0.989 * 0.98},
		{blockname.Slime, 0.8 * 0.98 * 0.4},
		{blockname.HoneyBlock, 0.8 * 0.98 * 0.4},
		{blockname.SoulSand, 0.6 * 0.98},
	} {
		t.Run(c.name, func(t *testing.T) {
			p, d, y := cartWorld(t, c.name, nil)
			var it *ItemActor
			onRegion(d, func(*world.Region) {
				it = p.s.spawnItem(d, ItemStack{Name: "minecraft:emerald", Count: 1},
					mgl32.Vec3{10.5, float32(y) + 1 + itemHalfSize, 3.5}, mgl32.Vec3{}, dropPickupDelay, dropThrowTime)
			})
			waitRegion(t, d, func(*world.Region) bool { return it.onGround })
			const speed = 0.5
			var got float32
			onRegion(d, func(*world.Region) {
				it.vel, it.next = mgl32.Vec3{0, 0, speed}, thought{}
				it.tick(it.entity)
				got = it.vel[2] / speed
			})
			if math.Abs(float64(got)-c.keep) > 1e-4 {
				t.Fatalf("one tick keeps %v of the speed, want %v", got, c.keep)
			}
		})
	}
}
