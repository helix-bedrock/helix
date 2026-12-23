package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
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
