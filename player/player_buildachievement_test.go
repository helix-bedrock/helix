package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"

	"github.com/helix-bedrock/helix/world"
)

// TestEveryonePacket checks that an achievement for everyone names no player.
func TestEveryonePacket(t *testing.T) {
	pk := everyonePacket(protocol.AchievementFreightStation)
	if pk == nil || pk.UsePlayerID || pk.EntityRuntimeID != -1 {
		t.Fatalf("sent as %+v", pk)
	}
}

// TestWithinReach checks the edges of the box players must be in.
func TestWithinReach(t *testing.T) {
	at := mgl32.Vec3{100, 64, -20}
	for _, c := range []struct {
		// off is how far from the beacon the player is.
		off  mgl32.Vec3
		want bool
	}{{mgl32.Vec3{10, 7, -10}, true}, {mgl32.Vec3{10.1, 0, 0}, false}, {mgl32.Vec3{0, -7.1, 0}, false}} {
		if got := withinReach(at.Add(c.off), at, beaconAwardReach); got != c.want {
			t.Errorf("%v off: %v", c.off, got)
		}
	}
}

// TestMapWall checks which walls of maps count: three by three explored maps of one scale that
// join up, anywhere around the frame.
func TestMapWall(t *testing.T) {
	build := func(row, col int) (w [mapWallSpan][mapWallSpan]wallMap) {
		for dz := range mapWallSide {
			for dx := range mapWallSide {
				w[row+dz][col+dx] = wallMap{ok: true, x: int32(dx * 256), z: int32(dz * 256), size: 256} //nolint:gosec // small
			}
		}
		return w
	}
	for _, at := range [][2]int{{0, 0}, {2, 2}, {1, 0}} {
		w := build(at[0], at[1])
		if !mapWall(&w) {
			t.Errorf("the wall at %v does not count", at)
		}
		w[at[0]+1][at[1]+2].ok = false
		if mapWall(&w) {
			t.Error("a wall with an unexplored map counts")
		}
		w = build(at[0], at[1])
		w[at[0]][at[1]], w[at[0]][at[1]+1] = w[at[0]][at[1]+1], w[at[0]][at[1]]
		if mapWall(&w) {
			t.Error("a wall out of order counts")
		}
	}
}

// TestHopperFurnace checks which hoppers join a furnace to a chest.
func TestHopperFurnace(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	hopper := cube.Pos{5, y + 3, 5}
	for _, c := range []struct {
		// above and front are the blocks above the hopper and the one it points down at.
		above, front string
		// at is the furnace's place, ok if there is one that counts.
		at cube.Pos
		ok bool
	}{
		{blockname.Furnace, blockname.Chest, hopper.Side(cube.FaceUp), true},
		{blockname.Barrel, blockname.Smoker, hopper.Side(cube.FaceDown), true},
		{blockname.Furnace, blockname.EnderChest, cube.Pos{}, false},
		{blockname.Furnace, blockname.BlastFurnace, cube.Pos{}, false},
		{blockname.Stone, blockname.Furnace, cube.Pos{}, false},
	} {
		onRegion(d, func(r *world.Region) {
			setNamed(t, p, r, hopper, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
			setNamed(t, p, r, hopper.Side(cube.FaceUp), c.above, nil)
			setNamed(t, p, r, hopper.Side(cube.FaceDown), c.front, nil)
			if at, ok := p.s.hopperFurnace(r, hopper); ok != c.ok || ok && at != c.at {
				t.Errorf("%s above, %s below: %v %v", c.above, c.front, at, ok)
			}
		})
	}
}

// TestHopperFromChestBoat checks that a hopper takes items from a chest boat above it and knows
// that the last one came from there.
func TestHopperFromChestBoat(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	at := cube.Pos{5, y + 1, 5}
	b := p.s.SpawnBoat(d, 0, true, mgl32.Vec3{5.5, float32(at[1]) + 1, 5.5}, 0)
	if b == nil || b.chest == nil {
		t.Fatal("no chest boat")
	}
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.Hopper, map[string]any{statename.FacingDirection: int32(0)})
	})
	waitRegion(t, d, func(r *world.Region) bool {
		h := p.s.chestAt(r, at)
		if h == nil {
			return false
		}
		h.fromCart = false
		b.chest.items[0] = ItemStack{Name: "minecraft:dirt", Count: 2}
		if !h.pullFrom(r, at.Side(cube.FaceUp)) {
			return false
		}
		if !h.fromCart || h.items[0].Empty() {
			t.Error("the hopper forgot where the item came from")
		}
		return true
	})
}

// TestPlainContainer checks which slots count as a chest for the achievement of emptying a cart.
func TestPlainContainer(t *testing.T) {
	for _, c := range []struct {
		// chest is the slots, plain and travels what they are.
		chest          Chest
		plain, travels bool
	}{
		{Chest{}, true, false}, {Chest{shulker: true}, true, false}, {Chest{ender: true}, false, false},
		{Chest{machine: chestBoatSlots}, true, true}, {Chest{machine: cartSpecs[nameChestMinecart].machine}, true, true},
		{Chest{machine: cartSpecs[nameHopperMinecart].machine}, false, false}, {Chest{machine: furnaceSpec}, false, false},
		{Chest{machine: machineSpecs[blockname.Hopper]}, false, false}, {Chest{machine: machineSpecs[blockname.Barrel]}, true, false},
	} {
		if p, tr := c.chest.plainContainer(), c.chest.travels(); p != c.plain || tr != c.travels {
			t.Errorf("%+v: plain %v travels %v", c.chest.machine, p, tr)
		}
	}
}
