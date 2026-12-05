package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/world/cube"
)

// The home component's restriction types BDS tells apart; any other value is "none".
const (
	homeRandomMovement = "random_movement"
	homeAllMovement    = "all_movement"
	// responseSetHome is the event response that sets the mob's home.
	responseSetHome = "set_home_position"
	// responseHomeBlockEvent is the event response that runs an event on the mob's home block.
	responseHomeBlockEvent = "execute_event_on_home_block"
)

// homeState is the mob's minecraft:home, nil without one.
func (m *Mob) homeState() *state.Home {
	if m.states == nil {
		return nil
	}
	return m.states.Home
}

// setHome matches BDS's set_home_position: a mob with minecraft:home gets the block its
// position is in, in its dimension, as its home. Others are left alone.
func (m *Mob) setHome() {
	h := m.homeState()
	if h == nil {
		return
	}
	p := m.body.Pos
	h.SetHome(behavior.Pos{
		X: int32(math.Floor(float64(p.X))), Y: int32(math.Floor(float64(p.Y))), Z: int32(math.Floor(float64(p.Z))),
	}, m.Dimension())
}

// homeFromSpawn matches BDS's first build of an actor: one spawned or born takes where it is
// as its home. One loaded or transformed does not. Called while the components are built.
func (m *Mob) homeFromSpawn() {
	if in := m.inst.Init(); in == definition.InitSpawned || in == definition.InitBorn {
		m.setHome()
	}
}

// Home implements behavior.Mob: the home when it is in the mob's dimension, with the
// restriction radius, or 0 when the restriction type is none, as BDS's goals read it.
func (m *Mob) Home() (behavior.Pos, int32, bool) {
	h := m.homeState()
	if h == nil {
		return behavior.Pos{}, 0, false
	}
	p, dim, ok := h.Get()
	if !ok || dim != m.Dimension() {
		return behavior.Pos{}, 0, false
	}
	var r int32
	switch t := h.Config().RestrictionType; t {
	case homeRandomMovement, homeAllMovement:
		r = h.Config().RestrictionRadius
	}
	return p, r, true
}

// FirstTick reports the mob's first tick since it was made or loaded, BDS's first-tick flag,
// which its tick clears at the end. The engine's after-think steps read it.
func (m *Mob) FirstTick() bool { return m.ticks <= 1 }

// SetOnHotBlock sets BDS's on-hot-block flag, which the engine's hot-block step sets each tick
// a hot block hurts the mob, and the pathfinder reads on its next searches.
func (m *Mob) SetOnHotBlock(on bool) { m.onHotBlock = on }

// HasHomeComponent implements behavior.HomeHolder: whether the mob has minecraft:home.
func (m *Mob) HasHomeComponent() bool { return m.homeState() != nil }

// homeBlockEvent matches BDS's execute_event_on_home_block: the named event runs on the block
// the mob's home is, as a creaking tells its heart it was hit or is crumbling. A mob without a
// home in its dimension does nothing.
func (m *Mob) homeBlockEvent(data json.RawMessage) {
	var j struct {
		Event string `json:"event"`
	}
	if json.Unmarshal(data, &j) != nil || j.Event == "" {
		return
	}
	h := m.homeState()
	if h == nil {
		return
	}
	p, dim, ok := h.Get()
	if !ok || dim != m.Dimension() {
		return
	}
	m.do(op{kind: opBlockEvent, pos: p, name: j.Event})
}

// nameCreakingHeart is the block a creaking is bound to.
const nameCreakingHeart = "minecraft:creaking_heart"

// boundToHeart is the is_bound_to_creaking_heart test: the mob's home is a creaking heart. A
// creaking whose heart was broken is not bound, and crumbles. A home in a chunk that is not
// loaded still counts: the heart cannot have been broken there.
func (m *Mob) boundToHeart() bool {
	h := m.homeState()
	if h == nil || m.v.r == nil {
		return false
	}
	p, dim, ok := h.Get()
	if !ok || dim != m.Dimension() {
		return false
	}
	b, loaded := m.v.r.Block(cube.Pos{int(p.X), int(p.Y), int(p.Z)}, 0)
	return !loaded || m.rt.Blocks.reg.Name(b) == nameCreakingHeart
}
