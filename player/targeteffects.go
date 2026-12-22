package player

// Effects on an entity a selector picked, for /effect. BDS's /effect takes any entity:
// a mob (an actor type with the Mob bit) gets or loses the effect as a potion would give
// it, anything else fails with commands.effect.failure.notAMob. Every method here runs on
// the region that owns the entity (RunOnTarget), IsMob anywhere.

// targetMob is the mob behind the target, false when the entity is not one BDS counts as
// a mob.
func (t EntityTarget) targetMob() (*Mob, bool) {
	m, ok := t.e.Owner().(*Mob)
	if !ok {
		return nil, false
	}
	if typ, known := m.s.reg.EntityTypes.ByName(m.m.Type()); known && !mobActorType(typ.RuntimeID) {
		return nil, false
	}
	return m, true
}

// IsMob reports whether the entity can have effects: a mob, as BDS's /effect asks.
func (t EntityTarget) IsMob() bool {
	if d := t.detail(); d != nil {
		return d.mob
	}
	_, ok := t.targetMob()
	return ok
}

// Effect is the amplifier of the target's effect with the ID, false when it does not have
// it or is not a mob.
func (t EntityTarget) Effect(id int32) (int32, bool) {
	m, ok := t.targetMob()
	if !ok {
		return 0, false
	}
	return m.m.Effects().Amplifier(id)
}

// Effects is a copy of the target's effects, nil when it is not a mob.
func (t EntityTarget) Effects() []ActiveEffect {
	m, ok := t.targetMob()
	if !ok {
		return nil
	}
	return m.m.Effects().Clone()
}

// GiveEffect gives a mob target the effect as a potion would, with BDS's checks on what
// the mob takes; other entities are left alone.
func (t EntityTarget) GiveEffect(e ActiveEffect) {
	if m, ok := t.targetMob(); ok {
		m.giveEffect(e)
	}
}

// RemoveEffect takes the effect with the ID from a mob target.
func (t EntityTarget) RemoveEffect(id int32) {
	if m, ok := t.targetMob(); ok {
		m.removeEffect(id)
	}
}

// ClearEffects takes every effect from a mob target.
func (t EntityTarget) ClearEffects() {
	if m, ok := t.targetMob(); ok {
		for len(*m.m.Effects()) > 0 {
			m.removeEffect((*m.m.Effects())[0].ID)
		}
	}
}
