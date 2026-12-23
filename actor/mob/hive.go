package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
)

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
	ctx := resolver{m}.Tester(m, nil, &p)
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
