package mob

import (
	"encoding/json"
	"slices"

	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/family"
	"github.com/helix-bedrock/entity/move"
	"github.com/helix-bedrock/entity/nav"
)

// refresh rebuilds the mob from its definition's components, as BDS's reload: goals,
// navigation, movement, attributes and size.
func (m *Mob) refresh() {
	m.inst.Refresh(m.tester(m.initOther), m.rebuild)
	m.initOther = nil
	// Saved values count only for the components the mob loaded with.
	m.savedInts = m.savedInts[:0]
	m.flagsChanged()
}

// rebuild reads the mob's parts from its active components comps: attributes,
// navigation, movement, states, sensors and goals.
func (m *Mob) rebuild(comps definition.Group) {
	order := m.classGoalsLast(m.inst.Order())
	prev := m.stateComps
	m.readAttributes(prev, comps)
	m.readStrength(comps)
	m.readNavigation(order, prev, comps)
	m.readMovement(order, prev, comps)
	m.readJump(comps)
	ctx := component.Context{World: goalWorld{&m.v}, Mob: m.goalSelf(), Resolver: resolver{m}, Readded: m.inst.Readded, Parser: m.rt.parser}
	m.readStates(ctx, comps)
	m.readPathSettings()
	m.readDynamicJump()
	m.readOpenDoors()
	m.readBreakDoors()
	m.scale = 1
	if m.states != nil && m.states.Scale != nil {
		m.scale = m.states.Scale.Value
	}
	m.rescale()
	m.readRideable()
	m.readSensors(ctx, comps)
	m.showComponents()
	m.rollHorns()
	goals, warnings := m.rt.Goals.Build(ctx, order, comps)
	for _, w := range warnings {
		m.rt.Log.Debug("mob goal", "type", m.typ, "warning", w)
	}
	goals.Update(&m.sel, func(name string) bool { return m.unchanged(name, prev, comps) })
}

// unchanged reports a component the mob already had with the same settings in prev and that no
// event added again: BDS's reload leaves it alone.
func (m *Mob) unchanged(name string, prev, comps definition.Group) bool {
	old, had := prev[name]
	now, has := comps[name]
	return had && has && string(old) == string(now) && !m.inst.Readded(name)
}

// readNavigation sets up the mob's navigation from its components; none leaves it
// without. One that did not change keeps its path.
func (m *Mob) readNavigation(order []string, prev, comps definition.Group) {
	n, name, ok, err := component.Navigation(order, comps)
	if !ok {
		m.nv, m.avoid = nil, nil
		return
	}
	if err != nil {
		m.rt.Log.Debug("mob navigation", "type", m.typ, "err", err)
	}
	if m.nv != nil && m.nv.Kind == n.Kind && m.unchanged(name, prev, comps) {
		return
	}
	m.nv = n
	m.avoid = m.rt.Blocks.descriptorMatcher(n.BlocksToAvoid)
	nm := m.navMob()
	m.nv.Init(&nm)
}

// readMovement reads the mob's movement component; none leaves it unable to move.
func (m *Mob) readMovement(order []string, prev, comps definition.Group) {
	mv, ok, err := component.ReadMovement(order, comps)
	if !ok && m.class.moveControl != "" {
		mv, ok = component.Movement{Name: m.class.moveControl, MaxTurn: defaultMaxTurn}, true
	}
	if !ok {
		m.hasMove = false
		return
	}
	if err != nil {
		m.rt.Log.Debug("mob movement", "type", m.typ, "err", err)
	}
	// Movement that comes anew brings a new control: a slime that turns on a target draws its wait again.
	if !m.unchanged(mv.Name, prev, comps) {
		m.slimer = move.Slimer{}
	}
	m.movement, m.hasMove = mv, true
	m.readSway(mv.JSON)
	m.ctl.MaxTurn = mv.MaxTurn
	// A mob with the dolphin control is moved in water by its speed setting, not by its base speed
	// under water, so it speeds up on the way to a treasure.
	m.body.Dolphin = mv.Name == componentname.MovementDolphin
}

// readJump reads whether the mob has a jump control, and gives squids their flag.
func (m *Mob) readJump(comps definition.Group) {
	_, static := comps[componentname.JumpStatic]
	_, dynamic := comps[componentname.JumpDynamic]
	m.jumpCtl = static || dynamic
	m.body.Squid = m.class.squid
}

// presetHealth gives a new mob its definition's fixed health before its components are
// first read on its first tick: BDS builds an actor's components as it is made, so its
// health is its own from the start (a creeper reads 20, never the default 10). A rolled
// range is left to that first read, which draws it once, and so is a component that only a
// component group has. A definition with neither makes a mob without a maximum.
func (m *Mob) presetHealth(def *definition.Definition) {
	if !listed(def, attribute.Health) {
		m.hp = newBoundlessHealth()
		return
	}
	l, ok := limits(def.Components[attribute.Health])
	if !ok || l.lo != l.hi {
		return
	}
	v := min(max(l.lo, l.min), l.max)
	m.setHealthRange(v)
}

// listed reports whether a definition has a component, by itself or in a component group.
func listed(def *definition.Definition, component string) bool {
	if _, ok := def.Components[component]; ok {
		return true
	}
	for _, g := range def.Groups {
		if _, ok := g[component]; ok {
			return true
		}
	}
	return false
}

// readAttributes reads the attribute components the minimal hookup uses; prev is what the
// last reload read.
func (m *Mob) readAttributes(prev, comps definition.Group) {
	if v, ok := m.roll(rollHealth, comps[attribute.Health]); ok {
		m.setHealthRange(v)
	}
	if m.savedHealth > 0 {
		// A save's health replaces the definition's once its components are read.
		m.hp.SetValue(m.savedHealth)
		m.savedHealth = 0
	}
	if v, ok := m.roll(rollMovement, comps[attribute.Movement]); ok {
		if l, _ := limits(comps[attribute.Movement]); l.capped {
			m.speedAttr.SetDefaultMax(l.max)
		}
		m.speedAttr.SetBase(v)
	}
	if v, _, ok := attributeValue(comps[attribute.UnderwaterMovement]); ok {
		m.underwaterSpeed = v
	}
	if v, _, ok := attributeValue(comps[attribute.LavaMovement]); ok {
		m.lavaSpeed = v
	}
	m.body.AirSpeed = defaultAirSpeed
	if v, _, ok := attributeValue(comps[attribute.FlyingSpeed]); ok {
		m.body.AirSpeed = v
	}
	if v, _, ok := attributeValue(comps[attribute.FollowRange]); ok {
		m.followRange.SetBase(v)
	}
	m.readKnockback(comps[attribute.KnockbackResistance])
	_, m.jumpStrengthMax, m.hasJumpStrength = attributeValue(comps[attribute.JumpStrength])
	if v, ok := m.roll(rollJump, comps[attribute.JumpStrength]); ok {
		m.jumpStrength = v
	}
	m.attack.SetRange(0, 0, 0)
	m.attackEffect = attackEffect{}
	// The plain attribute is what cats and ocelots hit with; the attack component goes before it.
	damage, _, plain := attributeValue(comps[attribute.AttackDamage])
	if plain {
		m.attack.SetRange(damage, damage, damage)
	}
	raw, hasAttack := comps[componentname.Attack]
	m.hasAttack = hasAttack || plain
	if hasAttack {
		var a struct {
			Damage json.RawMessage `json:"damage"`
		}
		if json.Unmarshal(raw, &a) == nil {
			var rg behavior.Range[float32]
			if rg.UnmarshalJSON(a.Damage) == nil {
				m.attack.SetRange(rg.Min, rg.Max, rg.Max)
			}
		}
		m.attackEffect = parseAttackEffect(raw)
	}
	// A collision box the reload leaves alone keeps the box a goal set, such as the breeze's
	// smaller box while it jumps.
	if raw, ok := comps[componentname.CollisionBox]; ok && !m.unchanged(componentname.CollisionBox, prev, comps) {
		var b struct{ Width, Height float32 }
		if json.Unmarshal(raw, &b) == nil {
			m.setSize(b.Width, b.Height)
		}
	}
	m.families = m.families[:0]
	if raw, ok := comps[componentname.TypeFamily]; ok {
		var f struct {
			Family []string `json:"family"`
		}
		if json.Unmarshal(raw, &f) == nil {
			m.families = append(m.families, f.Family...)
		}
	}
	m.monster = slices.Contains(m.families, family.Monster)
	m.flags.Set(behavior.FlagFireImmune, comps[componentname.FireImmune] != nil)
	if raw, ok := comps[componentname.Physics]; ok {
		var p struct {
			HasGravity   *bool `json:"has_gravity"`
			HasCollision *bool `json:"has_collision"`
		}
		if json.Unmarshal(raw, &p) == nil {
			m.flags.Set(FlagHasGravity, p.HasGravity == nil || *p.HasGravity)
			m.flags.Set(FlagCollision, p.HasCollision == nil || *p.HasCollision)
		}
	}
	m.persistent = m.persistent || comps[componentname.Persistent] != nil
}

// attributeValue reads an attribute component: value and max, value as a number or a range, or the
// value alone.
func attributeValue(raw json.RawMessage) (v, mx float32, ok bool) {
	if raw == nil {
		return 0, 0, false
	}
	var a struct {
		Value json.RawMessage `json:"value"`
		Max   *float32        `json:"max"`
	}
	if json.Unmarshal(raw, &a) != nil {
		// The short form is the value alone, as the warden's follow_range.
		a.Value = raw
	}
	if a.Value == nil {
		return 0, 0, false
	}
	var rg behavior.Range[float32]
	if rg.UnmarshalJSON(a.Value) != nil {
		return 0, 0, false
	}
	v = rg.Max
	mx = v
	if a.Max != nil {
		mx = *a.Max
	}
	return v, mx, true
}

// navMob is the mob as navigation sees it.
func (m *Mob) navMob() nav.Mob {
	nm := nav.Mob{
		Pos: m.body.Pos, Vel: m.body.Vel, Box: m.body.Box, Width: m.body.Width, Height: m.body.Height,
		CanFly: m.flags.Has(nav.ActorCanFly), CanSwim: m.flags.Has(nav.ActorCanSwim), CanWalk: m.flags.Has(nav.ActorCanWalk),
		OnGround: m.body.OnGround, WasInWater: m.body.WasInWater, InLava: m.body.WasInLava,
		HorizontalCollision: m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1],
		Actor:               flagActor{m}, Difficulty: m.rt.Env.Difficulty(), MobGriefing: m.rt.Env.MobGriefing(), Trace: m.trace,
		FireImmune: m.flags.Has(behavior.FlagFireImmune), OpensDoors: m.flags.Has(behavior.FlagDoorOpener),
		BreakDoors: m.breakDoorsOf(),
		Amphibious: m.hasMove && m.movement.Name == componentname.MovementAmphibious,
		NoNewPath:  m.flags.Has(behavior.FlagCannotTarget),
		Riding:     m.ride.vehicle != behavior.NoID,
		Wither:     m.class.wither, PreferredPath: m.prefPath != nil, OnHotBlock: m.onHotBlock,
		ClimbPowderSnow: m.climbsPowderSnow(),
	}
	if nm.Riding {
		nm.VehicleOnGround = actorOnGround(m.actor(m.ride.vehicle))
	}
	if m.hasMove {
		nm.MoveControl = &m.ctl
		if m.movement.Name == componentname.MovementDolphin {
			nm.MoveControl = dolphinControl{m}
		}
	}
	return nm
}

// actorOnGround reports whether a is on the ground: from its snapshot for another mob, so
// it reads nothing another mob's think may be writing. It is false for nil.
func actorOnGround(a behavior.Actor) bool {
	switch v := a.(type) {
	case *Snapshot:
		return v.onGround
	case moveActor:
		return v.OnGround()
	}
	return false
}

// flagActor is the navigation's view of the mob's actor flags.
type flagActor struct{ m *Mob }

func (a flagActor) Flag(n int) bool { return a.m.flags.Has(n) }

func (a flagActor) SetFlag(n int, on bool) { a.m.SetFlag(n, on) }
