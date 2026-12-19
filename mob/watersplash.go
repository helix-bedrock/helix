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
	// gameEventSplash is the game event posted when a body gets into water.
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

// waterSplash is a mob getting into water, matching BDS: when its in-water flag turns on
// (wasIn was off), the splash sound unless it is silent, then the splash game event, both at
// the middle of its box. Getting out of water makes no sound, and a mob has no underwater
// enter or exit sounds (those are the player's). Runs: move.
func (m *Mob) waterSplash(wasIn bool) {
	if wasIn || !m.body.WasInWater {
		return
	}
	at := behavior.Vec3{X: m.body.Pos.X, Y: (m.body.Box.Min.Y + m.body.Box.Max.Y) / 2, Z: m.body.Pos.Z}
	if !m.flags.Has(behavior.FlagSilent) {
		m.do(op{kind: opSplash, at: at, n: SplashData(m.body.Vel.X, m.body.Vel.Y, m.body.Vel.Z)})
	}
	m.postGameEvent(gameEventSplash, at)
}
