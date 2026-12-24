package circuit_test

import (
	"sync/atomic"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Facing state 3 of a piston points north, so it pushes towards smaller z.
func TestPistonPushesAndComesBack(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	stone := w.state(t, "minecraft:stone", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	arm := cube.Pos{1, surfaceY, 7}
	pushed := cube.Pos{1, surfaceY, 7}
	moved := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, pushed, stone)
		place(r, power, block)
	})
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, arm) == "minecraft:piston_arm_collision" && w.name(r, moved) == "minecraft:stone"
	})
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, arm) == "minecraft:air" && w.name(r, moved) == "minecraft:stone"
	})
}

func TestStickyPistonPullsBack(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(3)})
	stone := w.state(t, "minecraft:stone", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	first := cube.Pos{1, surfaceY, 7}
	moved := cube.Pos{1, surfaceY, 6}
	power := cube.Pos{1, surfaceY, 9}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, first, stone)
		place(r, power, block)
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, moved) == "minecraft:stone" })
	w.run(func(r *world.Region) { place(r, power, w.reg.Blocks.Air()) })
	w.wait(t, func(r *world.Region) bool {
		return w.name(r, first) == "minecraft:stone" && w.name(r, moved) == "minecraft:air"
	})
}

func TestPistonStoppedByObsidian(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	obsidian := w.state(t, "minecraft:obsidian", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	front := cube.Pos{1, surfaceY, 7}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, front, obsidian)
		place(r, cube.Pos{1, surfaceY, 9}, block)
	})
	w.pass(8)
	w.run(func(r *world.Region) {
		if n := w.name(r, front); n != "minecraft:obsidian" {
			t.Errorf("obsidian became %s", n)
		}
	})
}

func TestPistonBreaksTorchInFront(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	torch := w.state(t, "minecraft:torch", nil)
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	front := cube.Pos{1, surfaceY, 7}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		r.SetBlock(front, 0, torch)
		place(r, cube.Pos{1, surfaceY, 9}, block)
	})
	w.wait(t, func(r *world.Region) bool { return w.name(r, front) == "minecraft:piston_arm_collision" })
}

func TestPistonIgnoresPowerAtItsFront(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(3)})
	block := w.state(t, "minecraft:redstone_block", nil)
	at := cube.Pos{1, surfaceY, 8}
	front := cube.Pos{1, surfaceY, 7}
	w.run(func(r *world.Region) {
		place(r, at, piston)
		place(r, front, block)
	})
	w.pass(8)
	w.run(func(r *world.Region) {
		if n := w.name(r, cube.Pos{1, surfaceY, 6}); n == "minecraft:redstone_block" {
			t.Error("piston was powered through its front")
		}
	})
}

func TestPistonPushesItems(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.circuits.SetEntityBox(func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
		at := e.Position()
		return mgl32.Vec3{at[0] - 0.125, at[1], at[2] - 0.125}, mgl32.Vec3{at[0] + 0.125, at[1] + 0.25, at[2] + 0.125}, false, true
	})
	item := w.d.AddEntity(world.EntityConfig{UniqueID: 902, RuntimeID: 902, Pos: mgl32.Vec3{5.5, surfaceY, 4.5}})
	t.Cleanup(item.Remove)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(4)})
	w.run(func(r *world.Region) { place(r, cube.Pos{4, surfaceY, 4}, piston) })
	w.run(func(r *world.Region) { place(r, cube.Pos{3, surfaceY, 4}, w.state(t, "minecraft:redstone_block", nil)) })
	w.wait(t, func(r *world.Region) bool { return item.Position()[0] >= 6 })
}

// A player is pushed like anything else, and through the engine's hook: only the engine
// can tell the player's client.
func TestPistonPushesPlayers(t *testing.T) {
	t.Parallel()
	w := openWorld(t)
	w.circuits.SetEntityBox(func(e *world.Entity) (lo, hi mgl32.Vec3, mob, ok bool) {
		at := e.Position()
		return mgl32.Vec3{at[0] - 0.3, at[1], at[2] - 0.3}, mgl32.Vec3{at[0] + 0.3, at[1] + 1.8, at[2] + 0.3}, true, true
	})
	var pushed atomic.Bool
	w.circuits.SetEntityPush(func(_ *world.Region, e *world.Entity, p circuit.Push) bool {
		pushed.Store(true)
		e.Apply(world.Movement{Pos: e.Position().Add(p.By), Rot: e.Rotation(), OnGround: e.OnGround(), Tick: e.Tick()})
		return false
	})
	player := w.d.AddEntity(world.EntityConfig{UniqueID: 903, RuntimeID: 903, Pos: mgl32.Vec3{5.5, surfaceY, 4.5}})
	t.Cleanup(player.Remove)
	piston := w.state(t, "minecraft:piston", map[string]any{"facing_direction": int32(4)})
	w.run(func(r *world.Region) { place(r, cube.Pos{4, surfaceY, 4}, piston) })
	w.run(func(r *world.Region) { place(r, cube.Pos{3, surfaceY, 4}, w.state(t, "minecraft:redstone_block", nil)) })
	w.wait(t, func(r *world.Region) bool { return pushed.Load() && player.Position()[0] >= 6.3 })
}
