package player

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/game/effect"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// EffectInfinite is the duration of an effect that never runs out, as BDS's /effect
// infinite gives.
const EffectInfinite = effect.Infinite

// ActiveEffect is an effect a player has; Duration is the ticks left (EffectInfinite for
// an endless one).
type ActiveEffect = effect.Instance

// Effect returns the amplifier of the player's effect id, false if it does
// not have it. Runs: the player's region.
func (p *Player) Effect(id int32) (int32, bool) { return p.effects.Amplifier(id) }

// Effects returns the player's effects. Runs: the player's region.
func (p *Player) Effects() []ActiveEffect { return p.effects.Clone() }

// AddEffect gives the player effect id at amplifier (0 is level I), for
// duration ticks, with particles. Runs: the player's region.
func (p *Player) AddEffect(id, amplifier, duration int32) {
	p.GiveEffect(ActiveEffect{ID: id, Amplifier: amplifier, Duration: duration})
}

// GiveEffect gives the player an effect. An instant effect does its work at once, at full
// strength. One the player has already is merged by BDS's MobEffectInstance update
// (mergeEffect) and the player is told of it again, as BDS's onEffectUpdated.
// Effects are kept in ID order, as BDS keeps them in a vector by ID. Runs: the player's
// region.
func (p *Player) GiveEffect(e ActiveEffect) {
	if p.dead() {
		return
	}
	def, ok := p.s.game.effects.Get()[e.ID]
	if ok && def.Instant {
		if def.Apply != nil {
			def.Apply(p, e.Amplifier, 1)
		}
		p.flush()
		return
	}
	if !p.effectGiven(&e) {
		return
	}
	if ok && def.NoParticles {
		e.Hidden = true
	}
	now, added := p.effects.Give(e)
	op := byte(packet.MobEffectModify)
	if added {
		op = packet.MobEffectAdd
	}
	p.effectChanged(now, op, def, ok)
}

// effectChanged tells the player and those who see it about an effect given or changed,
// runs its Added hook and puts its modifiers on.
func (p *Player) effectChanged(e ActiveEffect, op byte, def *Effect, known bool) {
	p.send(&packet.MobEffect{
		EntityRuntimeID: p.runtimeID, Operation: op, EffectType: e.ID, Amplifier: e.Amplifier,
		Particles: !e.Hidden, Ambient: e.Ambient, Duration: e.Duration, Tick: p.tick(),
	})
	if known && def.Added != nil {
		def.Added(p, e.Amplifier)
	}
	p.applyEffectModifiers()
	p.sendVisibleEffects()
	p.flush()
}

// ApplyInstantEffect does an instant effect's work at scale (1 is full, as a splash
// potion right on the player), without giving the effect. False if id is not an instant
// effect. Runs: the player's region.
func (p *Player) ApplyInstantEffect(id, amplifier int32, scale float32) bool {
	def, ok := p.s.game.effects.Get()[id]
	if !ok || !def.Instant || def.Apply == nil {
		return false
	}
	def.Apply(p, amplifier, scale)
	p.flush()
	return true
}

// RemoveEffect takes effect id away from the player, with any weaker one stored behind
// it. Runs: the player's region.
func (p *Player) RemoveEffect(id int32) { p.removeEffect(id, EffectRemoved) }

// removeEffect takes effect id away for action, unless an EffectEvent listener keeps it.
func (p *Player) removeEffect(id int32, action EffectAction) {
	if _, had := p.effects.Amplifier(id); !had || !p.effectTaken(id, action) {
		return
	}
	if !p.effects.Remove(id) {
		return
	}
	p.effectGone(id)
}

// ClearEffects takes every effect away, as milk and death do. Runs: the player's region.
func (p *Player) ClearEffects() {
	for _, e := range p.Effects() {
		p.RemoveEffect(e.ID)
	}
}

// effectGone tells the player and those who see it that an effect went and runs its
// Removed hook.
func (p *Player) effectGone(id int32) {
	p.send(&packet.MobEffect{EntityRuntimeID: p.runtimeID, Operation: packet.MobEffectRemove, EffectType: id, Tick: p.tick()})
	if e, ok := p.s.game.effects.Get()[id]; ok && e.Removed != nil {
		e.Removed(p)
	}
	p.applyEffectModifiers()
	p.sendVisibleEffects()
	p.flush()
}

// tickEffects runs each effect's Tick and counts it down one tick, as BDS's
// MobEffectInstance tick: the kept effects count down too and go at 0; one
// that runs out gives way to the first kept effect, if any, else goes. The player is told
// of a kept effect coming back only when its level differs, as BDS's effect system.
// Runs: the player's region, once per tick.
func (p *Player) tickEffects() {
	if now := p.s.game.effects.Table(); now != p.effectTable {
		p.effectsRedefined(p.effectTable, now)
	}
	for i := 0; i < len(p.effects); {
		id := p.effects[i].ID
		left := p.effects[i].Left()
		if def, ok := p.s.game.effects.Get()[id]; ok && def.Tick != nil {
			def.Tick(p, p.effects[i].Amplifier, left)
		}
		// A Tick may have killed the player and cleared its effects.
		if i >= len(p.effects) || p.effects[i].ID != id {
			continue
		}
		switch p.effects[i].Countdown() {
		case effect.Gone:
			p.removeEffect(id, EffectExpired)
			if def, ok := p.s.game.effects.Get()[id]; ok && def.Expired != nil {
				def.Expired(p)
			}
			continue
		case effect.Restored:
			def, ok := p.s.game.effects.Get()[id]
			if ok {
				p.dropEffectModifiers(def)
			}
			p.effectChanged(p.effects[i], packet.MobEffectModify, def, ok)
		}
		i++
	}
}

// dropEffectModifiers takes def's modifiers off the attributes before a weaker level of it comes back: with Health
// Boost the health falls to the maximum without it, as measured on BDS 1.26.70.
func (p *Player) dropEffectModifiers(def *Effect) {
	for k, mod := range def.Modifiers {
		if i, ok := attributeIndex(mod.Attribute); ok {
			p.attributes[i].RemoveModifier(effectModifierID(def, k))
		}
	}
}

// effectsRedefined makes the player's effects what they are now, after a plugin that changed
// some was turned on or off: one that changed is taken off as it was and put on as it is, and
// one that is no more goes. Runs: the player's region.
func (p *Player) effectsRedefined(old, now *map[int32]*Effect) {
	p.effectTable = now
	if old == nil || len(p.effects) == 0 {
		return
	}
	for _, e := range p.Effects() {
		was, is := (*old)[e.ID], (*now)[e.ID]
		if was == nil || sameEntry(was, is) {
			continue
		}
		if was.Removed != nil {
			was.Removed(p)
		}
		if is == nil {
			p.RemoveEffect(e.ID)
			continue
		}
		p.effectChanged(e, packet.MobEffectModify, is, true)
	}
}

// effectsDied runs the Died hooks of the effects a dying player has (as BDS does), before
// death takes them away.
func (p *Player) effectsDied() {
	for _, e := range p.Effects() {
		if def, ok := p.s.game.effects.Get()[e.ID]; ok && def.Died != nil {
			def.Died(p, e.Amplifier)
		}
	}
}

// effectsHurt runs the Hurt hooks of the player's effects after it was hurt, as BDS does.
func (p *Player) effectsHurt(src DamageSource) {
	for _, e := range p.Effects() {
		if def, ok := p.s.game.effects.Get()[e.ID]; ok && def.Hurt != nil {
			def.Hurt(p, e.Amplifier, src)
		}
	}
}

// applyEffectModifiers puts the modifiers of the player's effects on its attributes and takes
// off those of effects it no longer has, as BDS adds an effect's modifiers when it is given
// and removes them when it goes: each modifier's amount is its Amount times the level
// (amplifier + 1), under its own UUID. The attribute instances work out their values; the
// ones that changed are sent. Runs only when the effects change.
func (p *Player) applyEffectModifiers() {
	want := p.effectModsScratch[:0]
	defs := p.s.game.effects.Get()
	for _, e := range p.effects {
		def, ok := defs[e.ID]
		if !ok {
			continue
		}
		for k, mod := range def.Modifiers {
			i, ok := attributeIndex(mod.Attribute)
			if !ok {
				continue
			}
			want = append(want, placedModifier{attr: i, mod: effectAttributeModifier(def, k, e.Amplifier)})
		}
	}
	var changed uint32
	for _, was := range p.effectMods {
		v, mx := p.attributes[was.attr].Value(), p.attributes[was.attr].Max()
		if !hasPlaced(want, was) && p.attributes[was.attr].RemoveModifier(was.mod.ID) && p.attributes.moved(was.attr, v, mx) {
			changed |= 1 << was.attr
		}
	}
	for _, w := range want {
		v, mx := p.attributes[w.attr].Value(), p.attributes[w.attr].Max()
		if p.attributes[w.attr].PutModifier(w.mod) && p.attributes.moved(w.attr, v, mx) {
			changed |= 1 << w.attr
		}
	}
	p.effectMods, p.effectModsScratch = append(p.effectMods[:0], want...), want
	// While loading there is no entity yet; the join sends every attribute.
	if p.entity == nil || changed == 0 {
		return
	}
	var out []protocol.Attribute
	for i := range playerAttributes {
		if changed&(1<<i) != 0 {
			out = append(out, p.attributes.entry(i))
		}
	}
	p.send(&packet.UpdateAttributes{EntityRuntimeID: p.runtimeID, Attributes: out, Tick: p.entity.Tick()})
	if changed&(1<<attrHealth) != 0 {
		p.showHealth()
	}
}

// effectAttributeModifier is def's k-th modifier as it goes on the attribute at amplifier
// amp: its amount times the level (amplifier + 1), on the maximum or the value, under its
// UUID (effectModifierID). Never saved: the effect puts it back.
func effectAttributeModifier(def *Effect, k int, amp int32) attribute.Modifier {
	mod := def.Modifiers[k]
	operand := attribute.OperandValue
	if mod.OnMax {
		operand = attribute.OperandMax
	}
	return attribute.Modifier{
		ID: effectModifierID(def, k), Name: mod.Name, Amount: mod.Amount * float32(amp+1),
		Operation: attribute.Operation(mod.Operation), Operand: operand, //nolint:gosec // the three operations fit
	}
}

// placedModifier is an effect's modifier on attribute attr (an index into playerAttributes).
type placedModifier struct {
	// attr is the attribute's index; mod the modifier on it.
	attr int
	mod  attribute.Modifier
}

// hasPlaced reports a modifier with p's attribute and ID in list.
func hasPlaced(list []placedModifier, p placedModifier) bool {
	for _, l := range list {
		if l.attr == p.attr && l.mod.ID == p.mod.ID {
			return true
		}
	}
	return false
}

// visibleEffects is the actor data those who see the player draw its effects' particles
// from: up to eight effects with particles, seven bits each (the ID and the ambient
// bit).
func (p *Player) visibleEffects() int64 { return p.effects.Visible() }

// sendVisibleEffects shows the player and those who see it its effects' particles. The
// player gets it too: its own client draws the particles around it from this data.
func (p *Player) sendVisibleEffects() {
	if p.entity == nil {
		return
	}
	pk := actorDataAt(p.runtimeID, protocol.EntityMetadata{protocol.EntityDataKeyVisibleMobEffects: p.visibleEffects()}, p.entity.Tick())
	p.send(pk)
	if r := p.entity.Region(); r != nil {
		r.Broadcast(p.eyeBlock(), pk, p.viewer)
	}
}

// saveEffects writes the player's effects as BDS saves them; no effects, no key.
func (p *Player) saveEffects(data map[string]any) { p.effects.Save(data) }

// loadEffects reads the effects BDS saved. They are put back without their Added hooks,
// since what those set (Absorption's extra health) was saved with the attributes.
func (p *Player) loadEffects(data map[string]any) {
	p.effects = effect.Load(data)
	p.applyEffectModifiers()
}

// sendEffects tells a joining player the effects it was saved with.
func (p *Player) sendEffects() {
	for _, e := range p.effects {
		p.send(&packet.MobEffect{
			EntityRuntimeID: p.runtimeID, Operation: packet.MobEffectAdd, EffectType: e.ID, Amplifier: e.Amplifier,
			Particles: !e.Hidden, Ambient: e.Ambient, Duration: e.Duration,
		})
	}
}

// EffectNamed returns a copy of the registered effect with the name, with or without the
// "minecraft:" prefix. Runs: anywhere.
func (s *Host) EffectNamed(name string) (Effect, bool) {
	name = identifier.Short(name)
	for _, e := range s.game.effects.Get() {
		if e.Name == name {
			return *e, true
		}
	}
	return Effect{}, false
}

// tick is the player's entity's tick, 0 before it has one.
func (p *Player) tick() uint64 {
	if p.entity == nil {
		return 0
	}
	return p.entity.Tick()
}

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
