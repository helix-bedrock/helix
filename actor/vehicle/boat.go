package vehicle

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// Water's depth states.
const (
	// liquidFalling is the first depth of falling liquid, which is a full block.
	liquidFalling = 8
	// liquidLevels is how many heights a liquid has.
	liquidLevels = 9
)

// An empty boat's own movement, as BDS 1.26.70 runs it for a boat no client steers, each tick in this
// order, measured in streams, columns and falls:
//   - the current of the liquid at its middle pushes it, and friction slows it: water, the
//     ground under it or nothing;
//   - it moves through the blocks' collision boxes;
//   - bubble columns push it;
//   - gravity (apply_gravity) pulls it down, and the water lifts it to its waterline, rocking on
//     the wave timer. So a boat just put down hangs a tick.
//
// The numbers of the buoyant component are entities/boat.json's: base_buoyancy 1, movement_type
// waves, big_wave_probability 0.03, big_wave_speed 10, liquid_blocks water.
const (
	// BoatWidth and BoatHeight are collision_box.
	BoatWidth  = 1.4
	BoatHeight = 0.455
	// BoatOffset matches BDS's height offset: the
	// boat's position, which BDS sends, saves and runs its physics on, is this far above
	// the bottom of its box. BDS adds it to where a boat is put.
	BoatOffset = 0.375

	boatBuoyancy     = 1.0
	boatBigWaveOdds  = 0.03
	boatBigWaveSpeed = 10
	// The timer grows by (horizontal speed * 30 + 1) * 0.05 a tick.
	boatTimerSpeed = 30
	boatTimerStep  = 0.05
	// Gravity: (vy - 0.04) * 0.98.
	boatGravity     = 0.04
	boatGravityDrag = 0.98
	// The float: how far under its waterline it is, scaled 0.9 and lifted 0.1, the waves'
	// (sin(timer) + 1) * 0.035, and the climb (submerged - waves - 0.1) * 0.15 at most
	// vy * 0.7 + 0.05.
	boatFloatScale  = 0.9
	boatFloatLift   = 0.1
	boatWaveHeight  = 0.035
	boatFloatRate   = 0.15
	boatFloatKeep   = 0.7
	boatFloatSpeed  = 0.05
	boatWaterDrag   = 0.9
	boatStillSpeed2 = 1e-8
	// boatFrictions is how often the friction slows it each tick, as measured in a stream, on
	// stone, ice, blue ice and slime.
	boatFrictions = 2
)

// The legacy_boat preset of entities/boat.json's pushable_by_entity. A player has no
// pushable_by_entity, so push_scale_other never pushes it back.
const (
	// boatPush is its strength_multiplier times its push_scale_self.
	boatPush = 0.1 * 0.5
	// boatPushMin is its min_distance.
	boatPushMin = 0.55
	// BoatPushReach is how far the box of who pushes grows on x and z.
	BoatPushReach = 0.2
)

// PushedByWalker is the push of someone at the point at walking into the boat at pos: away along the
// line between them, min(1, 1/distance) of the push, and none from nearer than the least distance.
func (b *Boat) PushedByWalker(pos, at mgl32.Vec3) {
	dx, dz := at[0]-pos[0], at[2]-pos[2]
	d := float32(math.Sqrt(float64(dx*dx + dz*dz)))
	if d < boatPushMin {
		return
	}
	g := min(1, 1/d) * boatPush / d
	b.Vel[0] -= dx * g
	b.Vel[2] -= dz * g
}

// bigWave is big_wave_speed when BDS's draw falls under big_wave_probability, else 1.
func bigWave(rnd *rand.Rand) float32 {
	if rnd.Float32() <= boatBigWaveOdds {
		return boatBigWaveSpeed
	}
	return 1
}

// boatFloat is BuoyancyComponent's canFloat and needToResurface for a boat whose feet are
// at y in block at: it floats when the water there reaches above its feet with no water
// over it, and comes up when water is over it too.
func (w World) boatFloat(r *world.Region, at cube.Pos, y float32) (floats, resurface bool) {
	if !w.boatWater(r, at) {
		return false, false
	}
	if w.boatWater(r, at.Add(cube.Pos{0, 1, 0})) {
		return false, true
	}
	return w.liquidHeight(r, at) > y, false
}

// waterLayers are a block's layers: a bubble column and a waterlogged block have their water in the second.
const waterLayers = 2

// boatWater reports whether the block at pos is or holds one of the boat's liquid_blocks: water.
func (w World) boatWater(r *world.Region, pos cube.Pos) bool {
	for layer := range uint8(waterLayers) {
		if b, ok := r.Block(pos, layer); ok && w.Shapes.Blocks.Properties(b).Material == registry.MaterialWater {
			return true
		}
	}
	return false
}

// liquidHeight matches BDS of the liquid at
// pos: the top of the block less a ninth per level of depth, a source and falling liquid
// (depth 8 and up) reaching the top. It is higher than liquidTop by a ninth.
func (w World) liquidHeight(r *world.Region, pos cube.Pos) float32 {
	depth := int32(0)
	if b, ok := r.Block(pos, 0); ok {
		depth, _ = w.Shapes.Blocks.States(b)[statename.LiquidDepth].(int32)
	}
	if depth >= liquidFalling {
		depth = 0
	}
	return float32(pos[1]) + 1 - float32(depth)/liquidLevels
}

// boatFriction is BoatMoveFrictionSystem's slow down: 0.9 floating or coming up; in any
// other block, water 0.9 or on the ground the friction of what it rests on; in air, on
// the ground the friction of the block below, over water 0.9, else none.
func (w World) boatFriction(r *world.Region, at cube.Pos, inWater, onGround bool) float32 {
	if inWater {
		return boatWaterDrag
	}
	b, ok := r.Block(at, 0)
	if !ok {
		return 1
	}
	below := at.Add(cube.Pos{0, -1, 0})
	if b != w.Shapes.Blocks.Air() {
		switch {
		case w.Shapes.Blocks.Properties(b).Material == registry.MaterialWater:
			return boatWaterDrag
		case onGround:
			// As BDS: the block's own friction,
			// or the one below when it has no collision box.
			if len(w.Shapes.Blocks.Properties(b).Collision) == 0 {
				return w.frictionOf(r, below)
			}
			return w.Shapes.Blocks.Properties(b).Friction
		}
		return 1
	}
	if onGround {
		return w.frictionOf(r, below)
	}
	if w.boatWater(r, below) {
		return boatWaterDrag
	}
	return 1
}

// frictionOf is the friction of the block at pos, air's when it is not loaded.
func (w World) frictionOf(r *world.Region, pos cube.Pos) float32 {
	b, ok := r.Block(pos, 0)
	if !ok {
		b = w.Shapes.Blocks.Air()
	}
	return w.Shapes.Blocks.Properties(b).Friction
}

// Boat is what moves a boat that no client steers. The zero value is a new boat's.
type Boat struct {
	// Vel is its speed in blocks a tick.
	Vel mgl32.Vec3
	// Columns is what the bubble columns it met did to its floating and riding.
	Columns Columns
	// timer is the wave timer.
	timer float64
}

// BoatBox is a boat's box at pos, its position (BoatOffset above the bottom).
func BoatBox(pos mgl32.Vec3) (lo, hi mgl32.Vec3) {
	half := float32(BoatWidth / 2)
	y := pos[1] - BoatOffset
	return mgl32.Vec3{pos[0] - half, y, pos[2] - half}, mgl32.Vec3{pos[0] + half, y + BoatHeight, pos[2] + half}
}

// boatSolidBox is a boat's box from its lower corner, as another vehicle's move meets it.
var boatSolidBox = registry.Box{0, 0, 0, BoatWidth, BoatHeight, BoatWidth}

// Drift is the start of an empty boat's tick at pos: the current that pushes it and the friction. It
// reports whether the boat then moves at all: a sunk one at rest on the ground does not. The
// caller lists what is around its box and calls Move.
func (b *Boat) Drift(w World, r *world.Region, pos mgl32.Vec3, ground bool) (moves bool) {
	if ground {
		// Slime and honey slow it as they slow items.
		k := w.Shapes.StandOnKeep(r, pos.Sub(mgl32.Vec3{0, BoatOffset, 0}), b.Vel[1])
		b.Vel[0] *= k
		b.Vel[2] *= k
	}
	lo, hi := BoatBox(pos)
	b.Vel = b.Vel.Add(w.current(r, lo, hi))
	at := world.BlockAt(pos)
	floats, resurface := w.boatFloat(r, at, pos[1])
	f := w.boatFriction(r, at, !b.sunk() && (floats || resurface), ground)
	for range boatFrictions {
		b.Vel[0] *= f
		b.Vel[2] *= f
	}
	if b.Vel.LenSqr() < boatStillSpeed2 && ground && b.sunk() {
		b.Vel = mgl32.Vec3{}
		return false
	}
	return true
}

// sunk reports whether the boat has lost its buoyant component.
func (b *Boat) sunk() bool {
	buoyant, _ := b.Columns.Buoyant()
	return !buoyant
}

// float is the end of an empty boat's tick, at pos after its move: gravity and the lift of the water,
// for the next tick's move. A sunk boat has neither, as BDS: its gravity is the buoyant component's.
// It keeps whatever up or down speed it has (the drag down kick of a live sink) until it hits something.
func (b *Boat) float(w World, r *world.Region, rnd *rand.Rand, pos mgl32.Vec3) {
	b.timer += float64((float32(math.Sqrt(float64(b.Vel[0]*b.Vel[0]+b.Vel[2]*b.Vel[2])))*boatTimerSpeed + 1) * bigWave(rnd) * boatTimerStep)
	if b.sunk() {
		return
	}
	_, waving := b.Columns.Buoyant()
	b.Vel[1] = (b.Vel[1] - boatGravity) * boatGravityDrag
	floats, resurface := w.boatFloat(r, world.BlockAt(pos), pos[1])
	if !floats && !resurface {
		return
	}
	sub, waves := float32(1), float32(0)
	if floats {
		sub = min(max((boatBuoyancy-(pos[1]-float32(math.Floor(float64(pos[1])))))*boatFloatScale+boatFloatLift, 0), 1)
		if waving {
			// movement_type waves; a column group's none floats it flat.
			waves = float32(math.Sin(b.timer)+1) * boatWaveHeight
		}
	}
	if sub != 0 {
		b.Vel[1] = min((sub-waves-boatFloatLift)*boatFloatRate, b.Vel[1]*boatFloatKeep+boatFloatSpeed)
	}
}

// Move is the boat's move from pos through the blocks and solids, the other boats and carts
// near it, its waves rolled with rnd. It returns where it ends and whether it stands on something there.
func (b *Boat) Move(w World, r *world.Region, rnd *rand.Rand, pos mgl32.Vec3, ground bool, solids []Solid) (mgl32.Vec3, bool) {
	lo, hi := BoatBox(pos)
	hitY := false
	for _, axis := range [...]int{1, 0, 2} {
		d := w.Shapes.Sweep(r, lo, hi, axis, b.Vel[axis])
		for _, o := range solids {
			d = shape.Clip(lo, hi, o.At, o.Box, axis, d)
		}
		if d != b.Vel[axis] {
			hitY = hitY || axis == 1
			if axis != 1 {
				b.Vel[axis] = 0
			}
		}
		lo[axis] += d
		hi[axis] += d
		pos[axis] += d
	}
	// As BDS: a downward move that hits lands it, and a move with no up or down part keeps
	// what it was, so a sunk boat (no gravity) resting on the ground stays on it.
	onGround := hitY && b.Vel[1] < 0 || b.Vel[1] == 0 && ground
	if hitY {
		b.Vel[1] = w.Shapes.Bounce(r, mgl32.Vec3{pos[0], lo[1], pos[2]}, b.Vel[1])
	}
	// The entity inside system after the move: every bubble column cell pushes the boat, the
	// one at the column's top no more than the ones under it.
	b.Vel[1], _ = w.Shapes.BubblePushCells(r, lo, hi, b.Vel[1], true)
	b.float(w, r, rnd, pos)
	return pos, onGround
}

// Enter readies a boat that is new in the world for its first tick: as measured on BDS 1.26.70, one put into blocks,
// as /summon puts it halfway into the floor, is pushed out of them as a new mob is. It returns where the boat is then.
func (b *Boat) Enter(w World, r *world.Region, pos mgl32.Vec3) mgl32.Vec3 {
	lo, hi := BoatBox(pos)
	body := physics.Body{Box: bodyBox(lo, hi)}
	body.Enter(enterWorld{w, r}, false)
	at := body.Box.Min
	return pos.Add(mgl32.Vec3{at.X, at.Y, at.Z}.Sub(lo))
}

// bodyBox is the box lo..hi as a body has it.
func bodyBox(lo, hi mgl32.Vec3) path.Box {
	return path.Box{Min: path.Vec3{X: lo[0], Y: lo[1], Z: lo[2]}, Max: path.Vec3{X: hi[0], Y: hi[1], Z: hi[2]}}
}

// enterWorld is the world a new boat is pushed out of: its blocks' boxes and nothing else.
type enterWorld struct {
	World
	r *world.Region
}

// Block is a block that does nothing to a body: only its boxes count.
func (enterWorld) Block(path.Pos) physics.Block { return physics.Block{} }

// MaterialAt is always air, as Block.
func (enterWorld) MaterialAt(path.Pos) path.Material { return path.MaterialAir }

// ContainsMaterial is always false: a boat floats by a rule of its own.
func (enterWorld) ContainsMaterial(physics.Box, path.Material) bool { return false }

// ContainsLiquid is always false, as ContainsMaterial.
func (enterWorld) ContainsLiquid(physics.Box) bool { return false }

// CollisionBoxes adds the boxes of the blocks around b.
func (w enterWorld) CollisionBoxes(dst []physics.Box, b physics.Box) []physics.Box {
	dst, _ = w.Shapes.BoxesAround(dst, w.r, b, physics.Vec3{})
	return dst
}
