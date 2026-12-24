package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// Door breaking: minecraft:annotation.break_door, run by entity's nav.DoorBreaking as BDS's
// system. Zombies, husks, drowned, zombie villagers and vindicators have it.

// The door break level events, matching BDS.
const (
	eventDoorBreak    = packet.LevelEventSoundZombieDoorCrash
	eventDestroyBlock = packet.LevelEventParticlesDestroyBlockNoSound
)

// DoorBreakHooks lets the engine or a plugin refuse a mob's door break before it starts (BDS's
// before-break event). Hooks that do not implement it allow every break.
type DoorBreakHooks interface {
	MayBreakDoor(m *Mob, p behavior.Pos) bool
}

// readBreakDoors adds or drops the break_door annotation's state as the component comes and
// goes, with actor flag 79 (DoorBreaker), as BDS's actor reload does.
func (m *Mob) readBreakDoors() {
	var cfg *nav.BreakDoors
	if m.states != nil && m.states.BreakDoor != nil {
		c := nav.DefaultBreakDoors()
		c.BreakTime, c.MinDifficulty = m.states.BreakDoor.BreakTime, m.states.BreakDoor.MinDifficulty
		cfg = &c
	}
	switch {
	case cfg != nil && m.breaking == nil:
		m.breaking, m.breakCfg = nav.NewDoorBreaking(*cfg), *cfg
	case cfg != nil:
		m.breaking.SetConfig(*cfg)
		m.breakCfg = *cfg
	case m.breaking != nil:
		nm := m.navMob()
		m.breaking.Reset(&nm, doorBreakHost{m})
		m.breaking = nil
	}
	m.flags.Set(nav.ActorDoorBreaker, cfg != nil)
}

// breakDoorsTick runs the break_door annotation's system for the mob, after its navigation.
// Runs: think.
func (m *Mob) breakDoorsTick(nm *nav.Mob) {
	if m.breaking == nil || m.nv == nil {
		return
	}
	m.breaking.Tick(pathWorld{&m.v}, nm, m.nv, doorBreakHost{m})
}

// breakDoorsOf is the annotation's settings as navigation's path following reads them, nil
// without the annotation. It points at the mob's own copy, so the tick allocates nothing.
func (m *Mob) breakDoorsOf() *nav.BreakDoors {
	if m.breaking == nil {
		return nil
	}
	return &m.breakCfg
}

// doorBreakHost is the mob as nav.DoorBreaking's host.
type doorBreakHost struct{ m *Mob }

func (h doorBreakHost) TargetID() int64 {
	if (goalWorld{&h.m.v}).Actor(h.m.target) == nil {
		return int64(behavior.NoID)
	}
	return int64(h.m.target)
}

func (h doorBreakHost) Collided() bool { return h.m.Collided() }

func (h doorBreakHost) RandomInt(n int32) int32 { return goalWorld{&h.m.v}.IRandom().NextInt(n) }

func (h doorBreakHost) LevelEvent(id int32, p path.Vec3, data int32) {
	h.m.DoorEvent(id, p, data)
}

func (h doorBreakHost) MayBreakDoor(p path.Pos) bool {
	if k, ok := h.m.hooks.(DoorBreakHooks); ok {
		return k.MayBreakDoor(h.m, p)
	}
	return true
}

// BreakDoor sets the door to air, as BDS (no drops; the other half goes with the neighbour
// update), then sends the break and destroy events.
func (h doorBreakHost) BreakDoor(p path.Pos, centre path.Vec3) {
	w := goalWorld{&h.m.v}
	door := w.Block(p)
	w.SetBlock(p, behavior.PlacedBlock{Name: blockname.Air}, h.m.ID())
	h.m.DoorEvent(eventDoorBreak, centre, 0)
	w.LevelEvent(eventDestroyBlock, centre, door.Name)
}

// minecraft:break_blocks and minecraft:ravager_blocked, as BDS 1.26.60 runs them.

// breakReach is how far past its sides the mob breaks blocks.
const breakReach = 0.1

// BlockBreaker is an engine whose mobs break the blocks they walk into: the block is broken by
// m as any block that breaks, with its drops, particles and game event.
type BlockBreaker interface {
	MobDestroyBlock(r *world.Region, p behavior.Pos, m *Mob)
}

// breakBlocksTick breaks every block of minecraft:break_blocks whose outline the mob's box,
// reaching a little past its sides, overlaps; nothing with mobgriefing off.
func (m *Mob) breakBlocksTick() {
	if m.breakable == nil || m.v.r == nil || !m.rt.Env.MobGriefing() {
		return
	}
	b := m.Box()
	b.Min.X, b.Min.Z, b.Max.X, b.Max.Z = b.Min.X-breakReach, b.Min.Z-breakReach, b.Max.X+breakReach, b.Max.Z+breakReach
	air := m.v.blocks.reg.Air()
	for x := floor32(b.Min.X); x <= ceil32(b.Max.X); x++ {
		for y := floor32(b.Min.Y); y <= ceil32(b.Max.Y); y++ {
			for z := floor32(b.Min.Z); z <= ceil32(b.Max.Z); z++ {
				p := path.Pos{X: x, Y: y, Z: z}
				id := m.v.block(p, 0)
				if id == air || !m.breakable(path.Block(id)) {
					continue
				}
				for _, o := range m.v.outlines(p, id) {
					if outlineHits(b.Min, b.Max, p, o) {
						m.do(op{kind: opTrample, pos: p})
						break
					}
				}
			}
		}
	}
}

// trample breaks the block at p unless an earlier mob already did.
func (m *Mob) trample(r *world.Region, p behavior.Pos) {
	if e, ok := m.rt.Env.(BlockBreaker); ok && m.breakable != nil && m.breakable(path.Block(m.v.block(p, 0))) {
		e.MobDestroyBlock(r, p, m)
	}
}

// Blocked is what a shield blocking the mob's hit does to a mob with minecraft:ravager_blocked:
// it runs a reaction and gives the strength of the push on the blocker. Without the component
// ok is false. Runs: the region's goroutine, outside the think phase.
func (m *Mob) Blocked(blocker behavior.Actor) (strength float32, ok bool) {
	if m.states == nil || m.states.RavagerBlocked == nil || m.stateEnv.World == nil {
		return 0, false
	}
	return m.states.RavagerBlocked.Blocked(&m.stateEnv, blocker), true
}

// outline is a block's outline box, relative to the block: the low corner, then the high one.
type outline = [6]float32

func ceil32(f float32) int32 { return int32(math.Ceil(float64(f))) } //nolint:gosec // world coordinates fit

func outlineHits(lo, hi behavior.Vec3, p path.Pos, o outline) bool {
	x, y, z := float32(p.X), float32(p.Y), float32(p.Z)
	return lo.X < x+o[3] && hi.X > x+o[0] && lo.Y < y+o[4] && hi.Y > y+o[1] && lo.Z < z+o[5] && hi.Z > z+o[2]
}
