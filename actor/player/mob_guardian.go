package player

import (
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/mob/guardian"
	"github.com/helix-bedrock/helix/world"
)

// The causes of damage a guardian's spikes ask for and deal.
const (
	causeMagic  = mob.CauseMagic
	causeThorns = mob.CauseThorns
)

// isGuardian reports a guardian or an elder guardian.
func (m *Mob) isGuardian() bool {
	return mob.IsGuardian(m.m.Type())
}

// spikes hurts the mob or player that hit a guardian while its spikes are out: not while
// it swims, and not for magic, a projectile or a block's explosion.
func (m *Mob) spikes(r *world.Region, by behavior.ID, cause DamageCause) {
	if by == behavior.NoID || !m.isGuardian() || m.m.Flag(guardian.FlagMoving) {
		return
	}
	if cause == causeMagic || cause == causeBlockBlast || cause == causeProjectile {
		return
	}
	switch e := m.s.entityByID(r, by).(type) {
	case *Mob:
		if e != m && e.entity != nil && !e.Dead() {
			e.hurtBy(guardian.SpikeDamage, behavior.NoID, causeThorns)
		}
	case *Player:
		if e.entity != nil && !e.dead() {
			e.s.game.sys.TakeHit(NewHit(e, guardian.SpikeDamage, DamageSource{Cause: causeThorns}))
		}
	}
}

// elderCurse is the elder guardian's curse, looked for with its age before this tick. Runs: the mob's apply.
func (m *Mob) elderCurse(r *world.Region) {
	if m.m.Type() != entityname.ElderGuardian || m.m.Dead() || !guardian.CurseDue(m.entity.UniqueID(), m.m.Lived()-1) {
		return
	}
	sc := m.s.scratch()
	defer sc.done()
	sc.list = r.AppendPlayers(sc.list)
	at := m.entity.Position()
	for _, e := range sc.list {
		p, ok := e.Owner().(*Player)
		if !ok || p.entity == nil || p.dead() {
			continue
		}
		if mode := p.GameMode(); mode != GameModeSurvival && mode != GameModeAdventure {
			continue
		}
		if d := p.entity.Position().Sub(at); !guardian.InRange(d.Dot(d)) {
			continue
		}
		if !p.needsCurse() {
			continue
		}
		p.GiveEffect(ActiveEffect{ID: EffectMiningFatigue, Amplifier: guardian.CurseAmplifier, Duration: guardian.CurseTicks})
		p.entity.Send(actorEvent(p.entity.RuntimeID(), guardian.EventCurse))
		p.send(actorEvent(p.entity.RuntimeID(), guardian.EventCurse))
	}
}

// needsCurse reports a player the elder's curse would change.
func (p *Player) needsCurse() bool {
	for _, e := range p.Effects() {
		if e.ID == EffectMiningFatigue {
			return guardian.Renews(e.Amplifier, e.Duration)
		}
	}
	return true
}
