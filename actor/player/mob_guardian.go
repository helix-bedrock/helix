package player

import (
	"github.com/helix-bedrock/entity/behavior"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// A guardian's spikes and an elder guardian's curse, as BDS's guardian has them.
const (
	// spikeDamage is what a mob that hits a guardian with its spikes out takes, as thorns.
	spikeDamage = 2
	causeMagic  = mob.CauseMagic
	causeThorns = mob.CauseThorns
	// flagMobMoving is the moving flag: a guardian's spikes are in while it swims.
	flagMobMoving = 34

	// An elder guardian looks for players to curse every curseEvery ticks: survival players
	// within curseRange with no mining fatigue, a weaker one than curseAmplifier, or less than
	// curseRenew ticks of it left get curseTicks of it and see the elder's ghost.
	curseEvery     = 100
	curseRange     = 50
	curseTicks     = 6000
	curseAmplifier = 2
	curseRenew     = 1200
	// actorEventCurse is the actor event, sent about the cursed player, that shows the ghost.
	actorEventCurse = 35
)

// isGuardian reports a guardian or an elder guardian.
func (m *Mob) isGuardian() bool {
	return mob.IsGuardian(m.m.Type())
}

// spikes hurts the mob or player that hit a guardian while its spikes are out: not while
// it swims, and not for magic, a projectile or a block's explosion.
func (m *Mob) spikes(r *world.Region, by behavior.ID, cause DamageCause) {
	if by == behavior.NoID || !m.isGuardian() || m.m.Flag(flagMobMoving) {
		return
	}
	if cause == causeMagic || cause == causeBlockBlast || cause == causeProjectile {
		return
	}
	switch e := m.s.entityByID(r, by).(type) {
	case *Mob:
		if e != m && e.entity != nil && !e.Dead() {
			e.hurtBy(spikeDamage, behavior.NoID, causeThorns)
		}
	case *Player:
		if e.entity != nil && !e.dead() {
			e.s.game.sys.TakeHit(NewHit(e, spikeDamage, DamageSource{Cause: causeThorns}))
		}
	}
}

// elderCurse is the elder guardian's curse. Runs: the mob's apply.
func (m *Mob) elderCurse(r *world.Region) {
	if m.m.Type() != entityname.ElderGuardian || m.m.Dead() {
		return
	}
	id := m.entity.UniqueID() % curseEvery
	if id < 0 {
		id = -id
	}
	if (r.CurrentTick()+id)%curseEvery != 0 {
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
		if d := p.entity.Position().Sub(at); d.Dot(d) >= curseRange*curseRange {
			continue
		}
		if !p.needsCurse() {
			continue
		}
		p.GiveEffect(ActiveEffect{ID: EffectMiningFatigue, Amplifier: curseAmplifier, Duration: curseTicks})
		p.entity.Send(actorEvent(p.entity.RuntimeID(), actorEventCurse))
		p.send(actorEvent(p.entity.RuntimeID(), actorEventCurse))
	}
}

// needsCurse reports a player the elder's curse would change.
func (p *Player) needsCurse() bool {
	for _, e := range p.Effects() {
		if e.ID == EffectMiningFatigue {
			return e.Amplifier < curseAmplifier || (e.Duration >= 0 && e.Duration < curseRenew)
		}
	}
	return true
}
