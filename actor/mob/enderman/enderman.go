// Package enderman is what an enderman does beside its components, as BDS 1.26.70 writes it in the
// enderman's own class: water hurts it every tick, and most hits it lives through teleport it.
//
// API: internal (one mob's own numbers; actor/mob is the way to an enderman).
package enderman

import "github.com/helix-bedrock/entity/behavior"

const (
	// WaterHurt is the drowning damage of every tick in water or rain.
	WaterHurt = 1
	// standsOdds is the one in how many hits it does not dodge.
	standsOdds = 10
)

// Dodges draws whether a hit teleports it before it lands, which happens only if it would live
// through the hit.
func Dodges(rnd behavior.Random, health, hit float32) bool {
	return rnd.NextInt(standsOdds) != 0 && health > hit
}

// Flees reports whether it teleports again once the damage was dealt.
func Flees(health, dealt float32) bool { return dealt > 0 && health > dealt }
