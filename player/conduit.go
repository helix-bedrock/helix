package player

import (
	"maps"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Conduits as BDS 1.26.70 runs them (the research note is private).
//
// Every 40 ticks the conduit checks that all 26 blocks around it hold water (a waterlogged
// block counts) and counts the prismarine and sea lanterns in its frame: the outer rings of
// three 5x5 squares through it, 42 blocks. 16 of them turn it on, with a reach of 16 blocks
// for each full 7; all 42 make it hunt the monsters near it. On it gives Conduit Power to
// the players in reach that are under water or in the rain.
const (
	nameConduit       = "minecraft:conduit"
	conduitEntityID   = "Conduit"
	conduitActiveTag  = "Active"
	conduitTargetTag  = "Target"
	conduitInterval   = 40
	conduitMinFrame   = 16
	conduitFullFrame  = 42
	conduitRangeStep  = 7
	conduitRangeBlock = 16
	// conduitEffectTicks is Conduit Power's duration, given again every check.
	conduitEffectTicks = 260
	// conduitHuntReach is how far a hunting conduit looks for and keeps a target.
	conduitHuntReach = 8
	// conduitDamage is the magic damage dealt to the target every check.
	conduitDamage = 4
	// conduitAmbientEvery is the game ticks between two ambient sounds.
	conduitAmbientEvery = 80
	// conduitShortBase and conduitShortSpread space the short ambient sounds.
	conduitShortBase, conduitShortSpread = 60, 40
	// conduitNoTarget is the saved Target when there is none.
	conduitNoTarget = int64(-1)
)

// conduitFrameBlocks are the blocks that count in a frame.
var conduitFrameBlocks = map[string]bool{
	"minecraft:prismarine": true, "minecraft:prismarine_bricks": true,
	"minecraft:dark_prismarine": true, "minecraft:sea_lantern": true,
}

// conduitFrame is the offsets of the frame: the outer rings of the 5x5 squares in the xy,
// xz and zy planes through the conduit, each block once.
var conduitFrame = func() []cube.Pos {
	var out []cube.Pos
	seen := map[cube.Pos]bool{}
	add := func(p cube.Pos) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for a := -2; a <= 2; a++ {
		for b := -2; b <= 2; b++ {
			if a != -2 && a != 2 && b != -2 && b != 2 {
				continue
			}
			add(cube.Pos{a, b, 0})
			add(cube.Pos{a, 0, b})
			add(cube.Pos{0, b, a})
		}
	}
	return out
}()

// Conduit is a conduit's block entity.
type Conduit struct {
	s     *Host
	saved map[string]any
	// active and hunting are the last check's result; reach is its effect reach.
	active, hunting bool
	reach           int32
	// target is the unique ID of the hunted monster, -1 for none.
	target    int64
	timer     int32
	nextShort int64
	found     []*world.Entity
}

// loadConduit brings back a saved conduit.
func (s *Host) loadConduit(saved map[string]any) *Conduit {
	c := &Conduit{s: s, saved: maps.Clone(saved), target: conduitNoTarget}
	if t, ok := saved[conduitTargetTag].(int64); ok {
		c.target = t
	}
	a, _ := saved[conduitActiveTag].(uint8)
	c.active = a != 0
	delete(c.saved, conduitTargetTag)
	delete(c.saved, conduitActiveTag)
	return c
}

// SaveData is what BDS saves of a conduit: whether it is on and its target.
func (c *Conduit) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(c.saved)
	if m == nil {
		m = map[string]any{"isMovable": uint8(1)}
	}
	m["id"] = conduitEntityID
	m["x"], m["y"], m["z"] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[conduitTargetTag] = c.target
	m[conduitActiveTag] = boolByte(c.active)
	return m
}

// NetworkData is what is saved: the client draws the shell and the eye from it.
func (c *Conduit) NetworkData(pos cube.Pos) map[string]any { return c.SaveData(pos) }

// Active reports whether the conduit was on at its last check.
func (c *Conduit) Active() bool { return c.active }

// TickBlockEntity plays the sounds of a conduit that is on, and checks it every 40 ticks.
func (c *Conduit) TickBlockEntity(r *world.Region, pos cube.Pos) {
	tick := r.CurrentTick()
	if c.active {
		if tick%conduitAmbientEvery == 0 {
			c.sound(r, pos, packet.SoundEventConduitAmbient)
		}
		if tick > c.nextShort {
			c.sound(r, pos, packet.SoundEventConduitShort)
			c.nextShort = tick + int64(rand.IntN(conduitShortSpread)) + conduitShortBase //nolint:gosec // gameplay randomness
		}
	}
	c.timer--
	if c.timer > 0 {
		return
	}
	c.timer = conduitInterval
	c.check(r, pos)
	if c.active {
		c.giveEffect(r, pos)
		c.hunt(r, pos)
	}
}

// check is BDS's frame check. A failed water test turns the conduit off with the deactivate
// sound and, as in BDS, sends nothing to the client until the next change.
func (c *Conduit) check(r *world.Region, pos cube.Pos) {
	was := c.active
	c.active, c.hunting = false, false
	for dx := -1; dx <= 1; dx++ {
		for dy := -1; dy <= 1; dy++ {
			for dz := -1; dz <= 1; dz++ {
				if (dx != 0 || dy != 0 || dz != 0) && !c.s.waterAt(r, pos.Add(cube.Pos{dx, dy, dz})) {
					if was {
						c.sound(r, pos, packet.SoundEventConduitDeactivate)
					}
					return
				}
			}
		}
	}
	n := int32(0)
	for _, off := range conduitFrame {
		if b, ok := r.Block(pos.Add(off), 0); ok && conduitFrameBlocks[c.s.reg.Blocks.Name(b)] {
			n++
		}
	}
	c.reach = conduitRangeBlock * (n / conduitRangeStep)
	c.active = n >= conduitMinFrame
	c.hunting = n >= conduitFullFrame
	if c.active && !was {
		c.sound(r, pos, packet.SoundEventConduitActivate)
	}
	r.SendBlockEntity(pos)
}

// giveEffect gives Conduit Power to the players in the reach cube around the block's corner
// that are under water or in the rain.
func (c *Conduit) giveEffect(r *world.Region, pos cube.Pos) {
	at, reach := blockVec(pos), float32(c.reach)
	c.found = r.AppendEntitiesIn(c.found[:0], at[0]-reach, at[2]-reach, at[0]+reach, at[2]+reach)
	defer clear(c.found)
	for _, e := range c.found {
		p, ok := e.Owner().(*Player)
		if !ok || p.dead() {
			continue
		}
		eye := e.Position()
		feet := mgl32.Vec3{eye[0], eye[1] - eyeHeight, eye[2]}
		if !inConduitCube(feet, at, reach) {
			continue
		}
		if !p.underWater() && !p.s.inRain(r, mgl32.Vec3{feet[0], feet[1] + playerHeight, feet[2]}) {
			continue
		}
		p.GiveEffect(ActiveEffect{ID: EffectConduitPower, Duration: conduitEffectTicks, Ambient: true})
		p.flush()
	}
}

// inConduitCube is BDS's reach test: strictly within reach on every axis.
func inConduitCube(p, at mgl32.Vec3, reach float32) bool {
	d := p.Sub(at)
	return abs32(d[0]) < reach && abs32(d[1]) < reach && abs32(d[2]) < reach
}

// hunt keeps or picks the target of a full conduit and hurts it. A target that died, dried
// or left the reach is dropped, and a new one is picked only at the next check.
func (c *Conduit) hunt(r *world.Region, pos cube.Pos) {
	old := c.target
	defer func() {
		if c.target != old {
			r.SendBlockEntity(pos)
		}
	}()
	if !c.hunting {
		c.target = conduitNoTarget
		return
	}
	at := blockVec(pos)
	if c.target != conduitNoTarget {
		if o, ok := c.s.entityByID(r, behavior.ID(c.target)).(*Mob); ok && o.entity != nil {
			d := o.entity.Position().Sub(at)
			if o.Dead() || !o.Wet() || d.Dot(d) >= conduitHuntReach*conduitHuntReach {
				c.target = conduitNoTarget
				return
			}
			c.sound(r, pos, packet.SoundEventConduitAttack)
			o.hurtBy(conduitDamage, behavior.NoID, DamageMagic)
			return
		}
	}
	c.target = c.pickTarget(r, at)
}

// pickTarget is a random live monster in water or rain within 8 blocks on every axis of the
// block, -1 for none.
func (c *Conduit) pickTarget(r *world.Region, at mgl32.Vec3) int64 {
	const reach = conduitHuntReach
	c.found = r.AppendEntitiesIn(c.found[:0], at[0]-reach, at[2]-reach, at[0]+1+reach, at[2]+1+reach)
	defer clear(c.found)
	n := 0
	for _, e := range c.found {
		o, ok := e.Owner().(*Mob)
		p := e.Position()
		if !ok || o.Dead() || !mob.MonsterType(o.Type()) || !o.Wet() ||
			p[0] < at[0]-reach || p[0] > at[0]+1+reach || p[1] < at[1]-reach || p[1] > at[1]+1+reach ||
			p[2] < at[2]-reach || p[2] > at[2]+1+reach {
			continue
		}
		c.found[n] = e
		n++
	}
	if n == 0 {
		return conduitNoTarget
	}
	return c.found[rand.IntN(n)].UniqueID() //nolint:gosec // gameplay randomness
}

// sound plays a conduit sound at the block's corner, as BDS does.
func (c *Conduit) sound(r *world.Region, pos cube.Pos, name string) {
	playSound(r, pos, soundEvent{name: name, pos: blockVec(pos), extra: -1}, nil)
}
