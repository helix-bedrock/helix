package mob

import (
	"math"
	"math/rand/v2"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// Env is what the mob runtime asks the rest of the engine: the parts of the world that are
// not blocks (other entities, players, game rules, the clock) and the actions a goal takes in
// it. The player package's Host implements it. Every call runs on the region that owns r; the
// read-only ones (Boxes, Actor, Entities, Players and the level settings) also run while many
// mobs think at once (world.Region.Parallel), and must then return snapshots of mobs, never
// the *Mob itself, and keep no shared scratch state.
type Env interface {
	// Boxes are the collision boxes of block b at pos, inside the block (doors and the other
	// computed shapes included).
	Boxes(r *world.Region, pos cube.Pos, b uint32) []registry.Box
	// BoxesFor are the collision boxes block b at pos has for the mob m, where it is now:
	// Boxes, but scaffolding, powder snow and end gateways hold only some entities.
	BoxesFor(r *world.Region, pos cube.Pos, b uint32, m *Mob) []registry.Box
	// Actor is the entity with the unique ID, or nil when it is gone.
	Actor(r *world.Region, id behavior.ID) behavior.Actor
	// Entities appends the entities whose boxes touch b, self left out.
	Entities(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor
	// Collidables appends the entities that are not mobs and carry is_collidable (the
	// boats and chest boats) whose boxes touch b, self left out.
	Collidables(r *world.Region, dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor
	// Pushables appends the entities that are neither players nor mobs but that mobs push (each
	// a PushedActor) whose boxes touch b.
	Pushables(r *world.Region, dst []behavior.Actor, b behavior.Box) []behavior.Actor
	// Players appends every player in r's dimension.
	Players(r *world.Region, dst []behavior.Actor) []behavior.Actor
	// DimensionID is the dimension's BDS number.
	DimensionID(d *world.Dimension) int32
	// DefaultGameMode, Difficulty and MobGriefing are the level's settings.
	DefaultGameMode() int
	Difficulty() int32
	MobGriefing() bool
	// TNTExplodes is the tntexplodes game rule.
	TNTExplodes() bool
	// SkyDarken is BDS's sky darkening in r's dimension, 0 to 11.
	SkyDarken(r *world.Region) int32
	// Rain and Thunder are the dimension's weather levels, 0 to 1.
	Rain(r *world.Region) float32
	Thunder(r *world.Region) float32
	// LevelEvent sends the level event at p with the block name as data.
	LevelEvent(r *world.Region, id int32, p behavior.Vec3, block string)
	// BreakBlock breaks the block at p as broken by the entity.
	BreakBlock(r *world.Region, p behavior.Pos, by behavior.ID)
	// SetBlock places a block a goal chose.
	SetBlock(r *world.Region, p behavior.Pos, b behavior.PlacedBlock, by behavior.ID)
	// Particle spawns a named particle effect.
	Particle(r *world.Region, name string, p behavior.Vec3)
	// BiomeTags are the tags of the biome at pos, BiomeName its name; false where the chunk
	// is not loaded.
	BiomeTags(r *world.Region, pos cube.Pos) ([]string, bool)
	BiomeName(r *world.Region, pos cube.Pos) (string, bool)
	// Temperature is the biome's temperature at pos, lowered with height as BDS's; false
	// where the chunk is not loaded.
	Temperature(r *world.Region, pos cube.Pos) (float32, bool)
	// RedstonePower is the power of the redstone at pos and around it, 0 to 15.
	RedstonePower(r *world.Region, pos cube.Pos) int32
	// DayTime is the overworld clock's time.
	DayTime() int32
	// GameRule is a boolean game rule by its lower case name; false if there is none.
	GameRule(name string) (value, ok bool)
	// RainingAt reports rain falling on pos: the weather, the biome and the sky.
	RainingAt(r *world.Region, pos cube.Pos) bool
	// BiomeRains reports that the biome at pos has rain; false where the
	// chunk is not loaded.
	BiomeRains(r *world.Region, pos cube.Pos) bool
	// SetDoorOpen opens or closes the door at p as a mob does, with its sound.
	SetDoorOpen(r *world.Region, p behavior.Pos, open bool)
	// LevelEventData sends the level event at p with a number as its data.
	LevelEventData(r *world.Region, id int32, p behavior.Vec3, data int32)
	// Mob is the mob with the unique ID in r, nil when there is none. It is only called
	// outside the think phase.
	Mob(r *world.Region, id behavior.ID) *Mob
	// OwnerBed is the bed the player owner sleeps in and the bed's other half; false when
	// owner is not a player asleep in a bed in r.
	OwnerBed(r *world.Region, owner behavior.ID) (bed, other behavior.Pos, ok bool)
	// OwnerSleeping reports the player owner asleep.
	OwnerSleeping(r *world.Region, owner behavior.ID) bool
	// ClaimBed gives the bed's block entity the pet; false when another pet has it. Safe
	// in the think phase.
	ClaimBed(r *world.Region, bed behavior.Pos, pet behavior.ID) bool
	// PetSleeps tells the player owner that pet lies down on its bed. Runs: Apply.
	PetSleeps(r *world.Region, owner behavior.ID, pet *Mob)
}

// view is one region seen by the mob runtime. It is filled for each mob tick and never kept.
type view struct {
	r      *world.Region
	blocks *Blocks
	env    Env
	rnd    *Random
	m      *Mob
	// chunk is the chunk block last read from.
	chunk world.ChunkCache
}

// block is the block at p on layer as mobs see it: every cell of a border column on layer 0
// reads as a barrier, so mobs neither move nor path into the column.
func (v *view) block(p path.Pos, layer uint8) uint32 {
	b, ok := v.r.CachedBlock(&v.chunk, cube.Pos{int(p.X), int(p.Y), int(p.Z)}, layer)
	if !ok {
		// An unloaded block reads as air; the world refuses moves into unloaded chunks.
		return v.blocks.reg.Air()
	}
	if layer == 0 {
		if border, _ := v.r.CachedBorderColumn(&v.chunk, int(p.X), int(p.Z)); border {
			return v.blocks.wall
		}
	}
	return b
}

func (v *view) loaded(p path.Pos) bool {
	_, ok := v.r.Block(cube.Pos{int(p.X), int(p.Y), int(p.Z)}, 0)
	return ok
}

// liquid is the state in the liquid layer, or the block itself when that layer is air and
// the block is a liquid.
func (v *view) liquid(p path.Pos) uint32 {
	b := v.block(p, 1)
	if b == v.blocks.reg.Air() {
		return v.block(p, 0)
	}
	return b
}

// boxesAt appends the world-space collision boxes the block at p has for a ray.
func (v *view) boxesAt(dst []path.Box, p path.Pos) []path.Box {
	return placeBoxes(dst, v.env.Boxes(v.r, cube.Pos{int(p.X), int(p.Y), int(p.Z)}, v.block(p, 0)), p)
}

// boxesForMob appends the world-space collision boxes the block at p has for the view's mob.
func (v *view) boxesForMob(dst []path.Box, p path.Pos) []path.Box {
	if v.m == nil {
		return v.boxesAt(dst, p)
	}
	return placeBoxes(dst, v.env.BoxesFor(v.r, cube.Pos{int(p.X), int(p.Y), int(p.Z)}, v.block(p, 0), v.m), p)
}

// placeBoxes appends boxes, which are inside the block at p, in world coordinates.
func placeBoxes(dst []path.Box, boxes []registry.Box, p path.Pos) []path.Box {
	for _, bx := range boxes {
		dst = append(dst, path.Box{
			Min: path.Vec3{X: float32(p.X) + bx[0], Y: float32(p.Y) + bx[1], Z: float32(p.Z) + bx[2]},
			Max: path.Vec3{X: float32(p.X) + bx[3], Y: float32(p.Y) + bx[4], Z: float32(p.Z) + bx[5]},
		})
	}
	return dst
}

func overlap(a, b path.Box) bool {
	return a.Min.X < b.Max.X && a.Max.X > b.Min.X && a.Min.Y < b.Max.Y && a.Max.Y > b.Min.Y && a.Min.Z < b.Max.Z && a.Max.Z > b.Min.Z
}

func floor32(f float32) int32 { return int32(math.Floor(float64(f))) }

// cells calls fn for each block cell b touches.
func cells(b path.Box, fn func(p path.Pos) bool) {
	for x := floor32(b.Min.X); x <= floor32(b.Max.X); x++ {
		for y := floor32(b.Min.Y); y <= floor32(b.Max.Y); y++ {
			for z := floor32(b.Min.Z); z <= floor32(b.Max.Z); z++ {
				if !fn(path.Pos{X: x, Y: y, Z: z}) {
					return
				}
			}
		}
	}
}

// --- path.World and nav.World ---

// pathWorld answers the pathfinder and navigation.
type pathWorld struct{ *view }

func (w pathWorld) Block(p path.Pos) path.Block  { return path.Block(w.block(p, 0)) }
func (w pathWorld) Liquid(p path.Pos) path.Block { return path.Block(w.liquid(p)) }
func (w pathWorld) Info(b path.Block) *path.BlockInfo {
	return w.blocks.Path(uint32(b))
}

func (w pathWorld) CollisionBox(b path.Block, p path.Pos) path.Box {
	boxes := w.env.Boxes(w.r, cube.Pos{int(p.X), int(p.Y), int(p.Z)}, uint32(b))
	if len(boxes) == 0 {
		return path.Box{}
	}
	out := registry.Box{1, 1, 1, 0, 0, 0}
	for _, bx := range boxes {
		for i := range 3 {
			out[i] = min(out[i], bx[i])
			out[i+3] = max(out[i+3], bx[i+3])
		}
	}
	return path.Box{
		Min: path.Vec3{X: float32(p.X) + out[0], Y: float32(p.Y) + out[1], Z: float32(p.Z) + out[2]},
		Max: path.Vec3{X: float32(p.X) + out[3], Y: float32(p.Y) + out[4], Z: float32(p.Z) + out[5]},
	}
}

func (w pathWorld) MinY() int32 { return int32(w.r.Dimension().Range()[0]) } //nolint:gosec // world heights fit

// Pathable matches BDS 1.26.60: each block type's own path-through check (pathable.go).
func (w pathWorld) Pathable(b path.Block, from, to path.Pos) bool {
	return w.pathable(uint32(b), from, to, 0)
}

func (w pathWorld) Door(p path.Pos) (facing int32, open, hinge bool) { return w.door(p) }

// door reads the door at p, either half, as BDS's DoorBlock does: facing
// (minecraft:cardinal_direction's value index, or the older direction state) and open_bit
// from the lower half, door_hinge_bit from the upper half. Helix keeps the hinge only on the
// upper half and open_bit only on the lower one.
func (v *view) door(p path.Pos) (facing int32, open, hinge bool) {
	lower, upper := p, p
	if stateTrue(v.blocks.reg.States(v.block(p, 0)), statename.UpperBlockBit) {
		lower.Y--
	} else {
		upper.Y++
	}
	s := v.blocks.reg.States(v.block(lower, 0))
	if d, ok := s[statename.Direction].(int32); ok {
		facing = d
	} else if d, ok := s[statename.CardinalDirection].(string); ok {
		facing = cardinalIndex(d)
	}
	return facing, stateTrue(s, statename.OpenBit), stateTrue(v.blocks.reg.States(v.block(upper, 0)), statename.DoorHingeBit)
}

// cardinalIndex is the value index of minecraft:cardinal_direction, which BDS's door code
// reads as the door's facing.
func cardinalIndex(d string) int32 {
	c, _ := direction.Parse(d)
	return int32(c)
}

func (w pathWorld) HeightRange() (lo, hi int32) {
	rg := w.r.Dimension().Range()
	return int32(rg[0]), int32(rg[1]) + 1 //nolint:gosec // world heights fit
}

func (w pathWorld) Height(x, z int32) (int32, bool) {
	h, ok := w.r.Height(int(x), int(z))
	return int32(h) - int32(w.r.Dimension().Range()[0]), ok //nolint:gosec // world heights fit
}

func (w pathWorld) IsDay() bool { return w.env.SkyDarken(w.r) < 4 }

func (w pathWorld) BorderBlock(x, z int32) (border, loaded bool) {
	return w.r.BorderColumn(int(x), int(z))
}

func (w pathWorld) SwimClear(a, b path.Vec3) bool { _, hit := w.clip(a, b); return !hit }

// clip walks the line from a to b block by block and returns the first point inside a
// block's collision box. A simple DDA, not yet BDS's clip.
func (v *view) clip(a, b path.Vec3) (path.Vec3, bool) {
	d := path.Vec3{X: b.X - a.X, Y: b.Y - a.Y, Z: b.Z - a.Z}
	l := float32(math.Sqrt(float64(d.X*d.X + d.Y*d.Y + d.Z*d.Z)))
	if l == 0 {
		return a, false
	}
	steps := int(min(l*4, 800)) + 1
	var buf [8]path.Box
	for i := 0; i <= steps; i++ {
		t := float32(i) / float32(steps)
		p := path.Vec3{X: a.X + d.X*t, Y: a.Y + d.Y*t, Z: a.Z + d.Z*t}
		cell := path.Pos{X: floor32(p.X), Y: floor32(p.Y), Z: floor32(p.Z)}
		for _, bx := range v.boxesAt(buf[:0], cell) {
			if p.X >= bx.Min.X && p.X <= bx.Max.X && p.Y >= bx.Min.Y && p.Y <= bx.Max.Y && p.Z >= bx.Min.Z && p.Z <= bx.Max.Z {
				return p, true
			}
		}
	}
	return b, false
}

// --- physics.World ---

type physWorld struct{ *view }

func (w physWorld) Block(p path.Pos) physics.Block { return w.blocks.Physics(w.block(p, 0)) }

func (w physWorld) MaterialAt(p path.Pos) path.Material {
	m := w.blocks.Path(w.block(p, 0)).Material
	if m == materialAir {
		return w.blocks.Path(w.block(p, 1)).Material
	}
	return m
}

func (w physWorld) CollisionBoxes(dst []path.Box, b path.Box) []path.Box {
	cells(path.Box{Min: path.Vec3{X: b.Min.X, Y: b.Min.Y - 1, Z: b.Min.Z}, Max: b.Max}, func(p path.Pos) bool {
		n := len(dst)
		dst = w.boxesForMob(dst, p)
		// Keep only those that touch b.
		keep := dst[:n]
		for _, bx := range dst[n:] {
			if overlap(bx, b) {
				keep = append(keep, bx)
			}
		}
		dst = keep
		return true
	})
	return w.shulkerBoxes(dst, b)
}

// shulkerBoxes adds the boxes of the entities with is_collidable touching b: shulkers, an
// immobile happy ghast, boats and chest boats. Matches BDS: such an entity is solid to mobs
// as a block is, so a mob walks into a boat's side and stands on its top. The vehicle the
// mob rides is left out.
func (w physWorld) shulkerBoxes(dst []path.Box, b path.Box) []path.Box {
	if w.r == nil || w.env == nil || w.m == nil {
		return dst
	}
	near := w.env.Entities(w.r, w.m.shulkerNear[:0], w.m.id, b)
	for _, e := range near {
		if e.Flag(state.FlagCollidable) {
			if bx := e.Box(); overlap(bx, b) {
				dst = append(dst, bx)
			}
		}
	}
	clear(near) // keep no removed entity alive
	near = w.env.Collidables(w.r, near[:0], w.m.id, b)
	for _, e := range near {
		if e.ID() == w.m.ride.vehicle {
			continue
		}
		if bx := e.Box(); overlap(bx, b) {
			dst = append(dst, bx)
		}
	}
	clear(near)
	w.m.shulkerNear = near[:0]
	return dst
}

// ContainsMaterial matches BDS: water is looked for in the block's liquid, so kelp, seagrass
// and other waterlogged blocks hold water; anything else in the block itself.
func (w physWorld) ContainsMaterial(b path.Box, m path.Material) bool {
	found := false
	cells(b, func(p path.Pos) bool {
		id := w.block(p, 0)
		if m == path.MaterialWater {
			id = w.liquid(p)
		}
		found = w.blocks.Path(id).Material == m
		return !found
	})
	return found
}

func (w physWorld) ContainsLiquid(b path.Box) bool {
	found := false
	cells(b, func(p path.Pos) bool {
		found = w.blocks.Goal(w.liquid(p)).Liquid
		return !found
	})
	return found
}

// --- behavior.World ---

type goalWorld struct{ *view }

func (w goalWorld) Random() behavior.Random       { return w.rnd }
func (w goalWorld) IRandom() behavior.Random      { return w.rnd }
func (w goalWorld) ThreadRandom() behavior.Random { return w.rnd }
func (w goalWorld) CurrentTick() uint64           { return uint64(max(w.r.CurrentTick(), 0)) } //nolint:gosec // clamped
func (w goalWorld) Actor(id behavior.ID) behavior.Actor {
	if id == behavior.NoID {
		return nil
	}
	return w.env.Actor(w.r, id)
}

func (w goalWorld) Entities(dst []behavior.Actor, self behavior.ID, b behavior.Box) []behavior.Actor {
	return w.env.Entities(w.r, dst, self, b)
}
func (w goalWorld) Players(dst []behavior.Actor) []behavior.Actor { return w.env.Players(w.r, dst) }
func (w goalWorld) DefaultGameMode() int                          { return w.env.DefaultGameMode() }
func (w goalWorld) Peaceful() bool                                { return w.env.Difficulty() == 0 }

// Brightness matches BDS: the dimension's brightness ramp at the raw
// brightness (0 below the world, the darkened sky above it).
func (w goalWorld) Brightness(p behavior.Pos) float32 {
	darken := uint8(min(max(w.env.SkyDarken(w.r), 0), 15)) //nolint:gosec // clamped
	ambient := float32(0)
	if w.env.DimensionID(w.r.Dimension()) == netherID {
		ambient = behavior.NetherAmbient
	}
	rg := w.r.Dimension().Range()
	var raw uint8
	switch {
	case int(p.Y) < rg[0]:
	case int(p.Y) > rg[1]:
		raw = 15 - darken
	default:
		raw = w.r.Brightness(cube.Pos{int(p.X), int(p.Y), int(p.Z)}, darken)
	}
	return behavior.BrightnessRamp(raw, ambient)
}

// netherID is the Nether's BDS dimension number.
const netherID = 1

func (w goalWorld) Block(p behavior.Pos) behavior.Block { return w.blocks.Goal(w.block(p, 0)) }
func (w goalWorld) LiquidMaterial(p behavior.Pos) path.Material {
	return w.blocks.Path(w.liquid(p)).Material
}
func (w goalWorld) ClearLine(a, b behavior.Vec3) bool { _, hit := w.clip(a, b); return !hit }
func (w goalWorld) Clip(a, b behavior.Vec3) (behavior.Vec3, bool) {
	return w.clip(a, b)
}
func (w goalWorld) IsDay() bool        { return w.env.SkyDarken(w.r) < 4 }
func (w goalWorld) RainLevel() float32 { return w.env.Rain(w.r) }

func (w goalWorld) AboveTopSolid(x, z int32) int32 {
	return w.aboveTopSolidFrom(x, int32(w.r.Dimension().Range()[1]), z) //nolint:gosec // world heights fit
}

// AboveTopSolidAt is the BlockPos form of getAboveTopSolidBlock: the search
// starts at p.Y, or the top when that is lower.
func (w goalWorld) AboveTopSolidAt(p behavior.Pos) int32 {
	return w.aboveTopSolidFrom(p.X, min(p.Y, int32(w.r.Dimension().Range()[1])), p.Z) //nolint:gosec // world heights fit
}

func (w goalWorld) aboveTopSolidFrom(x, top, z int32) int32 {
	low := int32(w.r.Dimension().Range()[0]) //nolint:gosec // world heights fit
	for y := top; y >= low; y-- {
		if w.blocks.Goal(w.block(path.Pos{X: x, Y: y, Z: z}, 0)).Solid {
			return y + 1
		}
	}
	return low
}

func (w goalWorld) MaxHeight() int32 { return int32(w.r.Dimension().Range()[1]) + 1 } //nolint:gosec // world heights fit

func (w goalWorld) SkyVisible(p behavior.Pos) bool { return p.Y >= w.HeightMap(p.X, p.Z) }

func (w goalWorld) LiquidBlock(p behavior.Pos) behavior.Block { return w.blocks.Goal(w.liquid(p)) }

func (w goalWorld) BoxHasLiquid(b behavior.Box) bool { return physWorld(w).ContainsLiquid(b) }

func (w goalWorld) BoxCollides(b behavior.Box) bool {
	var buf [16]path.Box
	return len(physWorld(w).CollisionBoxes(buf[:0], b)) > 0
}

func (w goalWorld) HeightMap(x, z int32) int32 {
	h, ok := w.r.Height(int(x), int(z))
	if !ok {
		return w.MinHeight()
	}
	return int32(h) //nolint:gosec // world heights fit
}

func (w goalWorld) MinHeight() int32  { return int32(w.r.Dimension().Range()[0]) } //nolint:gosec // world heights fit
func (w goalWorld) MobGriefing() bool { return w.env.MobGriefing() }
func (w goalWorld) LevelEvent(id int32, p behavior.Vec3, block string) {
	w.m.do(op{kind: opLevelEvent, n: id, at: p, name: block})
}
func (w goalWorld) BreakBlock(p behavior.Pos, by behavior.ID) {
	w.m.do(op{kind: opBreakBlock, pos: p, id: by})
}
func (w goalWorld) Passable(p behavior.Pos, _ behavior.ID) bool {
	return !w.blocks.Goal(w.block(p, 0)).BlocksMotion
}
func (w goalWorld) Particle(name string, p behavior.Vec3) {
	w.m.do(op{kind: opParticle, name: name, at: p})
}

// SeaLevel is the height just above the sea's highest block.
const SeaLevel = 63

func (w goalWorld) SeaLevel() int32 { return SeaLevel }
func (w goalWorld) BuiltOver(p behavior.Pos) bool {
	g := w.blocks.Goal(w.block(p, 0))
	return g.Material == materialAir || g.Liquid
}

func (w goalWorld) BlockState(p behavior.Pos, state string) (int32, bool) {
	switch v := w.blocks.reg.States(w.block(p, 0))[state].(type) {
	case int32:
		return v, true
	case uint8:
		return int32(v), true
	}
	return 0, false
}

func (w goalWorld) ChestOpen(behavior.Pos) bool { return false }
func (w goalWorld) ThunderLevel() float32       { return w.env.Rain(w.r) * w.env.Thunder(w.r) }
func (w goalWorld) SetBlock(p behavior.Pos, b behavior.PlacedBlock, by behavior.ID) {
	w.m.do(op{kind: opSetBlock, pos: p, placed: b, id: by})
}
func (w goalWorld) SetMobTarget(id, target behavior.ID) {
	w.m.do(op{kind: opSetMobTarget, id: id, other: target})
}
func (w goalWorld) MobEvent(id behavior.ID, event string, other behavior.ID) {
	w.m.do(op{kind: opMobEvent, id: id, name: event, other: other})
}
func (w goalWorld) GriefAllowed(behavior.Pos, behavior.ID) bool { return w.env.MobGriefing() }
func (w goalWorld) BaseGameAtLeast(int, int, int) bool          { return true }

// Random is a mob's own random: Java's nextGaussian pairing over a
// seeded generator. BDS draws from MT19937 streams; the numbers differ, the distributions
// match.
type Random struct {
	r        *rand.Rand
	gauss    float32
	hasGauss bool
}

// NewRandom returns a random seeded with seed.
func NewRandom(seed uint64) *Random {
	return &Random{r: rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))} //nolint:gosec // gameplay randomness
}

// NextInt returns a number in [0, n).
func (r *Random) NextInt(n int32) int32 {
	if n <= 0 {
		return 0
	}
	return r.r.Int32N(n)
}

// NextFloat returns a number in [0, 1).
func (r *Random) NextFloat() float32 { return r.r.Float32() }

// NextBool returns true half the time.
func (r *Random) NextBool() bool { return r.r.IntN(2) == 1 }

// NextGaussian returns a normal number, keeping the second of each pair.
func (r *Random) NextGaussian() float32 {
	if r.hasGauss {
		r.hasGauss = false
		return r.gauss
	}
	for {
		a, b := 2*r.r.Float64()-1, 2*r.r.Float64()-1
		s := a*a + b*b
		if s < 1 && s != 0 {
			m := math.Sqrt(-2 * math.Log(s) / s)
			r.gauss, r.hasGauss = float32(b*m), true
			return float32(a * m)
		}
	}
}

// SnowEnv is what an engine that knows biome snow cover implements on its Env, for the
// is_snow_covered filter; without it the test fails. Runs: any core, read only.
type SnowEnv interface {
	// SnowCovered reports the biome at pos has snow cover; ok is false where the chunk is
	// not loaded.
	SnowCovered(r *world.Region, pos cube.Pos) (covered, ok bool)
}
