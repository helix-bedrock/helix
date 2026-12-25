package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/protocol"
)

// The panda's roll (behavior.Roller), sneeze (behavior.Sneezer) and the item parts of
// snacking (behavior.Snacker). BDS 1.26.60's Panda
// constructor is the only one that adds RollCounterComponent; the panda's tick
// counts it up while it rolls (actor flag 67) and resets it otherwise.

// The panda's synched sit and lie amounts: how far into sitting down (or lying down) the
// client draws it, 0 to 1, and last tick's value.
const (
	dataSitAmount     = protocol.EntityDataKeySittingAmount
	dataSitAmountPrev = protocol.EntityDataKeySittingAmountPrevious
	dataLayAmount     = protocol.EntityDataKeyLayingAmount
	dataLayAmountPrev = protocol.EntityDataKeyLayingAmountPrevious
)

// The panda's sit and lie steps per tick: it goes down by sitStepDown and up by sitStepUp,
// matching BDS.
const (
	sitStepUp   = 0.15
	sitStepDown = 0.19
)

// rollTick is the panda's own tick, matching BDS: it moves the sitting transition along,
// moves the lie amount and keeps the roll counter.
func (m *Mob) rollTick() {
	m.sitTick()
	m.layTick()
	if m.flags.Has(behavior.FlagRolling) {
		m.rollCount++
	} else {
		m.rollCount = 0
	}
}

// sitTick moves the sit amount while the sitting transition flag is set. A sitting panda
// gets up (and stops sitting at 0); one that is not sits down (and sits at 1). The flag
// clears once the amount reaches either end, and the tick after, last tick's amount
// catches up.
func (m *Mob) sitTick() {
	if !m.flags.Has(behavior.FlagTransitionSitting) {
		if m.sitSettled {
			m.sitSettled = false
			m.setData(dataSitAmountPrev, m.floatData(dataSitAmount))
		}
		return
	}
	prev := m.floatData(dataSitAmount)
	m.setData(dataSitAmountPrev, prev)
	var amount float32
	if m.flags.Has(behavior.FlagSitting) {
		amount = min(1, prev-sitStepDown)
		if amount <= 0 {
			m.SetSitting(false)
		}
	} else {
		amount = max(0, prev+sitStepUp)
		if amount >= 1 {
			m.SetSitting(true)
		}
	}
	m.setData(dataSitAmount, amount)
	if c := min(max(amount, 0), 1); c >= 1 || c <= 0 {
		m.SetFlag(behavior.FlagTransitionSitting, false)
		m.sitSettled = true
	}
}

// layTick moves the lie amount towards 1 while the panda lies down and towards 0 otherwise.
func (m *Mob) layTick() {
	prev := m.floatData(dataLayAmount)
	m.setData(dataLayAmountPrev, prev)
	if m.flags.Has(behavior.FlagLayingDown) {
		m.setData(dataLayAmount, min(1, prev+sitStepUp))
	} else {
		m.setData(dataLayAmount, max(0, prev-sitStepDown))
	}
}

var _ behavior.Snacker = (*Mob)(nil)
