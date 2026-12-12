package mob

import "github.com/helix-bedrock/entity/behavior"

// The wither's state its two goals read (behavior.Dasher, behavior.DamageTracker). The boss
// itself runs in the engine, which asks for a dash and reads when one ended.

// witherState is the dash request and the damage tally of a wither.
type witherState struct {
	wantsDash, dashing bool
	// dashDelay is what the goal's last dash set the engine's timer to; dashEnded is set
	// until the engine took it.
	dashDelay int32
	dashEnded bool
	tally     []behavior.Damager
	// deathTicks, above 0, replaces how long the dead mob stays.
	deathTicks int32
}

// WantsDash implements behavior.Dasher.
func (m *Mob) WantsDash() bool { return m.wither.wantsDash }

// StartDash implements behavior.Dasher.
func (m *Mob) StartDash() { m.wither.dashing = true }

// EndDash implements behavior.Dasher.
func (m *Mob) EndDash(delay int32) {
	m.wither.wantsDash, m.wither.dashing = false, false
	m.wither.dashDelay, m.wither.dashEnded = delay, true
}

// ScaleAirSpeed implements behavior.Dasher.
func (m *Mob) ScaleAirSpeed(f float32) { m.body.AirSpeed *= f }

// Damagers implements behavior.DamageTracker: the tally in the order entities first hurt it.
func (m *Mob) Damagers(dst []behavior.Damager) []behavior.Damager {
	return append(dst, m.wither.tally...)
}

// AskDash sets whether the mob asks its dash goal for a dash. Runs: the mob's region,
// outside its think.
func (m *Mob) AskDash(on bool) { m.wither.wantsDash = on }

// Dashing reports a dash the goal is running.
func (m *Mob) Dashing() bool { return m.wither.dashing }

// TakeDashEnd reports, once, the delay a dash that ended asked for.
func (m *Mob) TakeDashEnd() (delay int32, ok bool) {
	if !m.wither.dashEnded {
		return 0, false
	}
	m.wither.dashEnded = false
	return m.wither.dashDelay, true
}

// AddDamage adds damage by the entity to the tally Damagers gives.
func (m *Mob) AddDamage(by behavior.ID, damage int32) {
	if by == behavior.NoID || damage <= 0 {
		return
	}
	for i := range m.wither.tally {
		if m.wither.tally[i].ID == by {
			m.wither.tally[i].Damage += damage
			return
		}
	}
	m.wither.tally = append(m.wither.tally, behavior.Damager{ID: by, Damage: damage})
}

// SetDeathTicks sets how many ticks the mob stays once dead before it is removed, for a
// boss whose death takes longer; 0 is the usual time.
func (m *Mob) SetDeathTicks(n int32) { m.wither.deathTicks = n }

// SetMaxHealth replaces the health attribute's base maximum; health above it is cut to it.
func (m *Mob) SetMaxHealth(v float32) {
	m.baseMaxHealth = v
	m.rolled[rollHealth] = rolledAttr{pending: v, has: true}
	m.maxHealth = v + m.healthBoost
	m.health = min(m.health, m.maxHealth)
}

// SetFollowRange replaces the follow_range attribute: how far a target may get before the
// target goals drop it, in blocks.
func (m *Mob) SetFollowRange(v float32) { m.followRange = v }

// SetBaseSpeed replaces the movement attribute's base value; its modifiers still apply.
func (m *Mob) SetBaseSpeed(v float32) {
	m.speedBase = v
	m.applySpeed()
}

var (
	_ behavior.Dasher        = (*Mob)(nil)
	_ behavior.DamageTracker = (*Mob)(nil)
)
