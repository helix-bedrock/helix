package mob

import (
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/path"
)

const (
	typeDolphin        = "minecraft:dolphin"
	movementDolphin    = "minecraft:movement.dolphin"
	movementAmphibious = "minecraft:movement.amphibious"
	// defaultMaxTurn is max_turn of a control that no definition sets.
	defaultMaxTurn = 30
)

// dolphinControl is the move control navigation sees on a dolphin: one it can ask to leap
// out of the water.
type dolphinControl struct{ m *Mob }

func (c dolphinControl) SetWantedPosition(p path.Vec3, speed float32) {
	c.m.ctl.SetWantedPosition(p, speed)
}

func (c dolphinControl) ClearWanted() { c.m.ctl.ClearWanted() }

// RequestBreach implements nav.Breacher.
func (c dolphinControl) RequestBreach() { c.m.dolphin.Breach = true }

// dolphinWorld is the dolphin control's world.
type dolphinWorld struct{ pathWorld }

func (w dolphinWorld) MaxHeight() int32 { return goalWorld{w.view}.MaxHeight() }

// SteerFloor implements move.WaterWorld.
func (w dolphinWorld) SteerFloor(p path.Pos) bool {
	return w.blocks.Goal(uint32(w.Block(p))).Ground
}

// dolphinMove is movement.dolphin.
func (m *Mob) dolphinMove(b *move.Body) {
	var stop func()
	if m.nv != nil && m.dolphin.Breaching {
		stop = m.stopNav
	}
	move.DolphinMove(dolphinWorld{pathWorld{&m.v}}, b, &m.ctl, &m.dolphin, m.underwaterSpeed, stop)
}

// stopNav stops the mob's navigation.
func (m *Mob) stopNav() {
	nm := m.navMob()
	m.nv.Stop(&nm)
}
