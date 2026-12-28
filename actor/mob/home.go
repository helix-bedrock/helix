package mob

import (
	"encoding/json"
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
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

// Lived is how many ticks the mob has run since it was made or loaded.
func (m *Mob) Lived() int32 { return m.ticks }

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
	return !loaded || m.rt.Blocks.reg.Name(b) == blockname.CreakingHeart
}

// homeDistance is home_distance, matching BDS: how far the mob's feet are from the middle of the
// bottom of its home block. False for a subject that is not the mob itself, without a home and in
// another dimension.
func (m *Mob) homeDistance() (float32, bool) {
	if m == nil {
		return 0, false
	}
	p, dim, ok := m.HomeAt()
	if !ok || dim != m.Dimension() {
		return 0, false
	}
	b := m.body.Box
	feet := behavior.Vec3{X: (b.Min.X + b.Max.X) / 2, Y: b.Min.Y, Z: (b.Min.Z + b.Max.Z) / 2}
	return dist(feet, behavior.Vec3{X: float32(p.X) + 0.5, Y: float32(p.Y), Z: float32(p.Z) + 0.5}), true
}

// BlockEventEnv is what an engine whose blocks answer entity events implements on its Env:
// a trigger aimed at a block (target "block"), such as a bee's minecraft:bee_returned_to_hive
// on its hive.
type BlockEventEnv interface {
	// BlockEvent runs the event on the block at p, sent by the mob. Runs: Apply.
	BlockEvent(r *world.Region, p behavior.Pos, event string, by *Mob)
}

// RunGoalTrigger implements behavior.TriggerRunner: a goal's trigger runs as BDS's goals run
// one, its filters tested with the block at p as the block subject, then sent to its target.
func (m *Mob) RunGoalTrigger(t *definition.Trigger, p behavior.Pos) {
	ctx := m.blockTester(p)
	if t.Filters != nil && !t.Filters.Eval(ctx) {
		return
	}
	m.inst.RunTrigger(t, ctx)
}

// SetHomeAt sets the mob's minecraft:home to p in the dimension, as a hive does for the bee it
// lets out. A mob without minecraft:home is left alone.
func (m *Mob) SetHomeAt(p behavior.Pos, dim int) {
	if m.states == nil {
		// The components are not built yet: keep the home until they are, as BDS's actor
		// has its home component from the start.
		m.pendingHome, m.pendingHomeDim, m.hasPendingHome = p, dim, true
		return
	}
	if h := m.homeState(); h != nil {
		h.SetHome(p, dim)
	}
}

// applyPendingHome puts a home set before the components were built on minecraft:home.
func (m *Mob) applyPendingHome() {
	if !m.hasPendingHome || m.states == nil {
		return
	}
	m.hasPendingHome = false
	if h := m.homeState(); h != nil {
		h.SetHome(m.pendingHome, m.pendingHomeDim)
	}
}

// HomeAt is the mob's minecraft:home in any dimension; false when it has none.
func (m *Mob) HomeAt() (p behavior.Pos, dim int, ok bool) {
	if m.hasPendingHome {
		return m.pendingHome, m.pendingHomeDim, true
	}
	if h := m.homeState(); h != nil {
		return h.Get()
	}
	return behavior.Pos{}, 0, false
}

// BlockBroken tells the mob's minecraft:block_sensor that the block at p was broken by the
// entity, nil for none. Runs: outside the think phase, on the region's goroutine.
func (m *Mob) BlockBroken(r *world.Region, p behavior.Pos, by behavior.Actor) {
	if m.states == nil || m.states.BlockSensor == nil || m.Dead() {
		return
	}
	m.v.r = r
	m.states.BlockSensor.BlockBroken(&m.stateEnv, p, by)
	m.snapshot()
}
