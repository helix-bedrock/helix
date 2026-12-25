// Package wither is what a wither's two goals share with the boss that runs in the engine: the dash
// the boss asks for, and the tally of who hurt it how much.
//
// API: internal (one mob's own state; actor/mob is the way to a wither).
package wither

import "github.com/helix-bedrock/entity/behavior"

// Dash is the dash the boss asks its goal for.
type Dash struct {
	// Wanted is set while the boss asks for one, Running while the goal runs it.
	Wanted, Running bool
	// delay is what the goal's last dash set the engine's timer to; ended is set until the
	// engine took it.
	delay int32
	ended bool
}

// End ends the dash; delay is the time until the next.
func (d *Dash) End(delay int32) { *d = Dash{delay: delay, ended: true} }

// TakeEnd reports, once, the delay a dash that ended asked for.
func (d *Dash) TakeEnd() (delay int32, ok bool) {
	if !d.ended {
		return 0, false
	}
	d.ended = false
	return d.delay, true
}

// Tally is who hurt it and how much, in the order they first did.
type Tally []behavior.Damager

// Add adds damage by the entity.
func (t *Tally) Add(by behavior.ID, damage int32) {
	if by == behavior.NoID || damage <= 0 {
		return
	}
	for i := range *t {
		if (*t)[i].ID == by {
			(*t)[i].Damage += damage
			return
		}
	}
	*t = append(*t, behavior.Damager{ID: by, Damage: damage})
}
