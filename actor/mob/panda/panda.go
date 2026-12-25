// Package panda is how a panda sits down, lies down and rolls, as BDS 1.26.70's panda class: the
// amounts the client draws it by, and the counter of its roll. The items it snacks on and its
// sneeze are in actor/mob.
//
// API: internal (one mob's own numbers; actor/mob is the way to a panda).
package panda

// The steps of the sit and lie amounts each tick, both from 0 to 1.
const (
	stepUp   = 0.15
	stepDown = 0.19
)

// Pose is a panda's own state.
type Pose struct {
	// Settled is set when the sit amount reached an end, until the tick after let last tick's
	// amount catch up.
	Settled bool
	// Rolled is how many ticks it has been rolling.
	Rolled int32
}

// Roll counts the ticks of a roll.
func (p *Pose) Roll(rolling bool) {
	if rolling {
		p.Rolled++
	} else {
		p.Rolled = 0
	}
}

// Sit is the sit amount after a tick of the sitting transition, and whether it reached the end it
// goes to. A sitting panda gets up, to 0; one that is not sits down, to 1.
func Sit(amount float32, sitting bool) (next float32, there bool) {
	if sitting {
		next = min(1, amount-stepDown)
		return next, next <= 0
	}
	next = max(0, amount+stepUp)
	return next, next >= 1
}

// Lie is the lie amount after a tick: towards 1 while it lies down, towards 0 otherwise.
func Lie(amount float32, lying bool) float32 {
	if lying {
		return min(1, amount+stepUp)
	}
	return max(0, amount-stepDown)
}
