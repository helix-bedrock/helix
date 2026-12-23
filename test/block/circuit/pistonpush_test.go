package circuit_test

import (
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// pushY is one above the ground, so that slime does not hold on to it.
const pushY = surfaceY + 1

// pushWorld is a world with a piston at x=4 facing +x, with front in front of it if not
// empty, that records every push; power starts it.
func pushWorld(t *testing.T, front string) (w *testWorld, got func(id int64) (circuit.Push, bool), power func(r *world.Region)) {
	w = openWorld(t)
	var mu sync.Mutex
	pushes := map[int64]circuit.Push{}
	w.circuits.SetEntityBox(func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
		at := e.Position()
		return mgl32.Vec3{at[0] - 0.1, at[1], at[2] - 0.1}, mgl32.Vec3{at[0] + 0.1, at[1] + 0.2, at[2] + 0.1}, false, true
	})
	w.circuits.SetEntityPush(func(_ *world.Region, e *world.Entity, p circuit.Push) bool {
		mu.Lock()
		pushes[e.UniqueID()] = p
		mu.Unlock()
		e.Apply(world.Movement{Pos: e.Position().Add(p.By), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()})
		return false
	})
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(4)})
	w.run(func(r *world.Region) {
		place(r, cube.Pos{4, pushY, 4}, piston)
		if front != "" {
			place(r, cube.Pos{5, pushY, 4}, w.state(t, front, nil))
		}
	})
	got = func(id int64) (circuit.Push, bool) {
		mu.Lock()
		defer mu.Unlock()
		p, ok := pushes[id]
		return p, ok
	}
	power = func(r *world.Region) { place(r, cube.Pos{3, pushY, 4}, w.state(t, "minecraft:redstone_block", nil)) }
	return w, got, power
}

func addAt(t *testing.T, w *testWorld, id int64, pos mgl32.Vec3) {
	e := w.d.AddEntity(world.EntityConfig{UniqueID: id, RuntimeID: uint64(id), Pos: pos})
	t.Cleanup(e.Remove)
}

// The arm says it is the arm: the engine moves only what pistons may push with it.
func TestPistonArmPushSaysArm(t *testing.T) {
	t.Parallel()
	w, got, power := pushWorld(t, "")
	addAt(t, w, 911, mgl32.Vec3{5.5, pushY, 4.5})
	w.waitAfter(t, power, func(*world.Region) bool {
		p, ok := got(911)
		return ok && p.Arm && !p.Launch
	})
}

// A moved slime block throws what it pushes, and a moved block pushes only with its shape.
func TestPistonMovedBlockPush(t *testing.T) {
	t.Parallel()
	w, got, power := pushWorld(t, "minecraft:slime")
	// Every moved block is a bottom half.
	w.circuits.SetMovedShape(func(*world.Region, cube.Pos, uint32) (lo, hi mgl32.Vec3, ok bool) {
		return mgl32.Vec3{}, mgl32.Vec3{1, 0.5, 1}, true
	})
	addAt(t, w, 912, mgl32.Vec3{6.5, pushY + 0.1, 4.5})
	addAt(t, w, 913, mgl32.Vec3{6.5, pushY + 0.7, 4.5})
	w.waitAfter(t, power, func(*world.Region) bool {
		p, ok := got(912)
		return ok && p.Launch && !p.Arm
	})
	if _, pushed := got(913); pushed {
		t.Fatal("a half block pushed what was above its shape")
	}
}

// A moving block's box for entities is its shape over the whole blocks it was in at the
// start of the tick and is in now, as BDS: moving +x it is in the block it left on the
// first step and over both on the second.
func TestMovingBlockBox(t *testing.T) {
	t.Parallel()
	w, _, power := pushWorld(t, "minecraft:stone")
	w.circuits.SetMovedShape(func(*world.Region, cube.Pos, uint32) (lo, hi mgl32.Vec3, ok bool) {
		return mgl32.Vec3{}, mgl32.Vec3{1, 0.5, 1}, true
	})
	var seen [][2]mgl32.Vec3
	w.waitAfter(t, power, func(r *world.Region) bool {
		lo, hi, ok := circuit.MovingBlockBox(r, cube.Pos{6, pushY, 4})
		if ok && (len(seen) == 0 || seen[len(seen)-1] != [2]mgl32.Vec3{lo, hi}) {
			seen = append(seen, [2]mgl32.Vec3{lo, hi})
		}
		return len(seen) >= 2
	})
	want := [][2]mgl32.Vec3{{{-1, 0, 0}, {0, 0.5, 1}}, {{-1, 0, 0}, {1, 0.5, 1}}}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("boxes %v, want %v", seen, want)
		}
	}
}

// A piston moved on slime goes to the client with its own block entity inside the moving
// block, as BDS sends it: the client draws the piston's head from it while it travels.
func TestPistonMovedPistonKeepsHead(t *testing.T) {
	t.Parallel()
	w, _, power := pushWorld(t, "minecraft:slime")
	sticky := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(1)})
	w.run(func(r *world.Region) { place(r, cube.Pos{5, pushY + 1, 4}, sticky) })
	var carried map[string]any
	w.waitAfter(t, power, func(r *world.Region) bool {
		be, ok := r.BlockEntity(cube.Pos{6, pushY + 1, 4})
		if !ok {
			return false
		}
		data := be.NetworkData(cube.Pos{6, pushY + 1, 4})
		if data[nbtkey.ID] != nbtkey.BlockEntityMovingBlock {
			return false
		}
		carried, _ = data["movingEntity"].(map[string]any)
		return true
	})
	if carried[nbtkey.ID] != nbtkey.BlockEntityPistonArm || carried["Sticky"] != uint8(1) {
		t.Fatalf("moving piston sent with %v, want its sticky piston block entity", carried)
	}
}

// A moving block saved after its piston was done with it, as worlds stopped in the middle of a push once kept, is set
// down when it loads.
func TestStuckMovingBlockIsSetDown(t *testing.T) {
	t.Parallel()
	w, _, power := pushWorld(t, "minecraft:stone")
	moving, stone := w.state(t, "minecraft:moving_block", nil), w.state(t, "minecraft:stone", nil)
	at, stuck := cube.Pos{6, pushY, 4}, cube.Pos{6, pushY, 8}
	var saved map[string]any
	w.waitAfter(t, power, func(r *world.Region) bool {
		if be, ok := r.BlockEntity(at); ok && saved == nil {
			saved = be.SaveData(stuck)
		}
		b, _ := r.Block(at, 0)
		return saved != nil && b == stone
	})
	w.waitAfter(t, func(r *world.Region) {
		r.SetBlock(stuck, 0, moving)
		be, ok := r.Dimension().BlockEntityMaker().Load(stuck, saved)
		if !ok || !r.SetBlockEntity(stuck, be) {
			t.Error("the moving block did not load")
		}
	}, func(r *world.Region) bool {
		b, _ := r.Block(stuck, 0)
		return b == stone
	})
}
