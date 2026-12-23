package mob

import (
	"encoding/json"
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/nav"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/helix-data/entityname"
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
	order := m.inst.Order()
	prev := m.stateComps
	m.readAttributes(comps)
	m.readStrength(comps)
	m.readNavigation(order, prev, comps)
	m.readMovement(order, comps)
	m.readJump(comps)
	ctx := component.Context{World: goalWorld{&m.v}, Mob: m.goalSelf(), Resolver: resolver{m}, Readded: m.inst.Readded}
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
func (m *Mob) readMovement(order []string, comps definition.Group) {
	mv, ok, err := component.ReadMovement(order, comps)
	if !ok && m.typ == entityname.Dolphin {
		// BDS's dolphin has its control from its class: its definition names none.
		mv, ok = component.Movement{Name: movementDolphin, MaxTurn: defaultMaxTurn}, true
	}
	if !ok {
		m.hasMove = false
		return
	}
	if err != nil {
		m.rt.Log.Debug("mob movement", "type", m.typ, "err", err)
	}
	m.movement, m.hasMove = mv, true
	m.readSway(mv.JSON)
	m.ctl.MaxTurn = mv.MaxTurn
}

// readJump reads whether the mob has a jump control, and gives squids their flag.
func (m *Mob) readJump(comps definition.Group) {
	_, static := comps[jumpStatic]
	_, dynamic := comps[jumpDynamic]
	m.jumpCtl = static || dynamic
	m.body.Squid = isSquid(m.typ)
}

// presetHealth gives a new mob its definition's fixed health before its components are
// first read on its first tick: BDS builds an actor's components as it is made, so its
// health is its own from the start (a creeper reads 20, never the default 10). A rolled
// range is left to that first read, which draws it once.
func (m *Mob) presetHealth(def *definition.Definition) {
	l, ok := limits(def.Components[attrHealth])
	if !ok || l.lo != l.hi {
		return
	}
	v := min(max(l.lo, l.min), l.max)
	m.setHealthRange(v)
}

// readAttributes reads the attribute components the minimal hookup uses.
func (m *Mob) readAttributes(comps definition.Group) {
	if v, ok := m.roll(rollHealth, comps[attrHealth]); ok {
		m.setHealthRange(v)
	}
	if m.savedHealth > 0 {
		// A save's health replaces the definition's once its components are read.
		m.hp.SetValue(m.savedHealth)
		m.savedHealth = 0
	}
	if v, ok := m.roll(rollMovement, comps[attrMovement]); ok {
		m.speedAttr.SetBase(v)
	}
	if v, _, ok := attributeValue(comps["minecraft:underwater_movement"]); ok {
		m.underwaterSpeed = v
	}
	if v, _, ok := attributeValue(comps["minecraft:lava_movement"]); ok {
		m.lavaSpeed = v
	}
	m.body.AirSpeed = defaultAirSpeed
	if v, _, ok := attributeValue(comps["minecraft:flying_speed"]); ok {
		m.body.AirSpeed = v
	}
	if v, _, ok := attributeValue(comps["minecraft:follow_range"]); ok {
		m.followRange.SetBase(v)
	}
	m.readKnockback(comps[attrKnockbackResistance])
	_, m.jumpStrengthMax, m.hasJumpStrength = attributeValue(comps[attrJump])
	if v, ok := m.roll(rollJump, comps[attrJump]); ok {
		m.jumpStrength = v
	}
	m.attackMin = 0
	m.attack.SetRange(0, 0, 0)
	m.attackEffect = attackEffect{}
	raw, hasAttack := comps["minecraft:attack"]
	m.hasAttack = hasAttack
	if hasAttack {
		var a struct {
			Damage json.RawMessage `json:"damage"`
		}
		if json.Unmarshal(raw, &a) == nil {
			var rg behavior.Range[float32]
			if rg.UnmarshalJSON(a.Damage) == nil {
				m.attackMin = rg.Min
				m.attack.SetRange(rg.Max, rg.Max, rg.Max)
			}
		}
		m.attackEffect = parseAttackEffect(raw)
	}
	if raw, ok := comps["minecraft:collision_box"]; ok {
		var b struct{ Width, Height float32 }
		if json.Unmarshal(raw, &b) == nil {
			m.setSize(b.Width, b.Height)
		}
	}
	m.families = m.families[:0]
	if raw, ok := comps["minecraft:type_family"]; ok {
		var f struct {
			Family []string `json:"family"`
		}
		if json.Unmarshal(raw, &f) == nil {
			m.families = append(m.families, f.Family...)
		}
	}
	m.monster = slices.Contains(m.families, "monster")
	m.flags.Set(behavior.FlagFireImmune, comps["minecraft:fire_immune"] != nil)
	if raw, ok := comps["minecraft:physics"]; ok {
		var p struct {
			HasGravity   *bool `json:"has_gravity"`
			HasCollision *bool `json:"has_collision"`
		}
		if json.Unmarshal(raw, &p) == nil {
			m.flags.Set(FlagHasGravity, p.HasGravity == nil || *p.HasGravity)
			m.flags.Set(FlagCollision, p.HasCollision == nil || *p.HasCollision)
		}
	}
	m.persistent = m.persistent || comps["minecraft:persistent"] != nil
}

// attributeValue reads an attribute component: value and max, value as a number or a range.
func attributeValue(raw json.RawMessage) (v, mx float32, ok bool) {
	if raw == nil {
		return 0, 0, false
	}
	var a struct {
		Value json.RawMessage `json:"value"`
		Max   *float32        `json:"max"`
	}
	if json.Unmarshal(raw, &a) != nil || a.Value == nil {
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
		OnGround: m.body.OnGround, WasInWater: m.body.WasInWater, InLava: m.body.Travel() == physics.TravelLava,
		HorizontalCollision: m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1],
		Actor:               flagActor{m}, Difficulty: m.rt.Env.Difficulty(), MobGriefing: m.rt.Env.MobGriefing(), Trace: m.trace,
		FireImmune: m.flags.Has(behavior.FlagFireImmune), OpensDoors: m.flags.Has(behavior.FlagDoorOpener),
		BreakDoors: m.breakDoorsOf(),
		Amphibious: m.hasMove && m.movement.Name == movementAmphibious,
		NoNewPath:  m.flags.Has(behavior.FlagCannotTarget),
		Riding:     m.ride.vehicle != behavior.NoID,
		Wither:     m.typ == entityname.Wither, PreferredPath: m.prefPath != nil, OnHotBlock: m.onHotBlock,
		ClimbPowderSnow: m.climbsPowderSnow(),
	}
	if nm.Riding {
		nm.VehicleOnGround = actorOnGround(m.actor(m.ride.vehicle))
	}
	if m.hasMove {
		nm.MoveControl = &m.ctl
		if m.movement.Name == movementDolphin {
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
