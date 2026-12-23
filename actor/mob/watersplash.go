package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
)

// The splash sound's data, matching BDS: the speed a body hits the water at, as
// min(sqrt((vx²+vz²)·splashFlatScale + vy²)·splashVolumeScale, 1), sent as that fraction of
// splashDataScale.
const (
	// splashFlatScale weighs the horizontal speed against the vertical one.
	splashFlatScale = 0.2
	// splashVolumeScale turns the weighted speed into the sound's volume.
	splashVolumeScale = 0.2
	// splashDataScale is the volume 1 as the sound's data carries it, 2^24-1.
	splashDataScale = 16777215
	// gameEventSplash is the game event posted when a body gets into water or lava.
	gameEventSplash = "splash"
)

// SplashData is the splash sound's data for a body moving at velocity (vx, vy, vz) blocks a
// tick as it gets into water, matching BDS: 0 when still, up to 16777215 for a fast fall.
func SplashData(vx, vy, vz float32) int32 {
	v := float32(math.Sqrt(float64((vx*vx+vz*vz)*splashFlatScale + vy*vy)))
	return int32(min(v*splashVolumeScale, 1) * splashDataScale)
}

// SplashHooks is what an engine that shows mobs getting into water implements on its Hooks:
// the splash sound at p (the middle of the mob's box) with data from [SplashData], with no
// entity type, to everyone near, matching BDS. It runs in the mob's Apply.
type SplashHooks interface {
	Splash(m *Mob, p behavior.Vec3, data int32)
}

// LiquidChange is what a body does in the tick it meets a liquid, besides getting its feet
// into water: see [MeetLiquid].
type LiquidChange uint8

const (
	// LiquidSame is nothing new.
	LiquidSame LiquidChange = iota
	// LiquidHeadIn is the head going under water. Only a player's makes a sound.
	LiquidHeadIn
	// LiquidHeadOut is the head coming out of water. Only a player's makes a sound.
	LiquidHeadOut
	// LiquidLavaIn is the body getting into lava, which posts the splash game event and makes
	// no sound.
	LiquidLavaIn
)

// Wet is what of a body is in a liquid.
type Wet struct {
	// Water is the body in water, Lava the body in lava, Head the eyes in water.
	Water, Lava, Head bool
}

// MeetLiquid is the change from was, a tick ago, to now, matching BDS: the head's comes
// before the lava's. The caller leaves out spectators and bodies that ride something.
func MeetLiquid(was, now Wet) LiquidChange {
	switch {
	case now.Head && !was.Head:
		return LiquidHeadIn
	case was.Head && !now.Head:
		return LiquidHeadOut
	case now.Lava && !was.Lava:
		return LiquidLavaIn
	}
	return LiquidSame
}

// wet is what of the mob the last move found in a liquid.
func (m *Mob) wet() Wet {
	return Wet{Water: m.body.WasInWater, Lava: m.body.WasInLava, Head: m.body.HeadInWater}
}

// waterSplash is a mob getting into water, matching BDS: when its in-water flag turns on
// (wasIn was off), the splash sound unless it is silent, then the splash game event, both at
// the middle of its box. Getting out of water makes no sound, and a mob has no underwater
// enter or exit sounds (those are the player's). Runs: move.
func (m *Mob) waterSplash(wasIn bool) {
	if wasIn || !m.body.WasInWater {
		return
	}
	at := m.middle()
	if !m.flags.Has(behavior.FlagSilent) {
		m.do(op{kind: opSplash, at: at, n: SplashData(m.body.Vel.X, m.body.Vel.Y, m.body.Vel.Z)})
	}
	m.postGameEvent(gameEventSplash, at)
}

// lavaSplash is a mob getting into lava, matching BDS: the splash game event at the middle of
// its box, and no sound. Not while it rides something. Runs: move.
func (m *Mob) lavaSplash(was Wet) {
	if MeetLiquid(was, m.wet()) == LiquidLavaIn && m.Vehicle() == behavior.NoID {
		m.postGameEvent(gameEventSplash, m.middle())
	}
}

// middle is the middle of the mob's box.
func (m *Mob) middle() behavior.Vec3 {
	return behavior.Vec3{X: m.body.Pos.X, Y: (m.body.Box.Min.Y + m.body.Box.Max.Y) / 2, Z: m.body.Pos.Z}
}
