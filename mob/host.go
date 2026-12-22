package mob

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
)

// The Mob is its definition's Host.

// NameTag is the mob's name tag, "" for none.
func (m *Mob) NameTag() string { return m.nameTag }

// NextFloat draws from the region's random.
func (m *Mob) NextFloat() float32 {
	if m.v.rnd == nil {
		return 0
	}
	return m.v.rnd.NextFloat()
}

// BeforeEvent lets every event run; the scripting event is not hooked up yet.
func (m *Mob) BeforeEvent(string, definition.Tester) bool { return true }

// Respond runs a response other than set_property. play_sound and the rest are not hooked up
// yet; they are logged once at debug.
func (m *Mob) Respond(r definition.Response, _ definition.Tester) {
	if r.Name == responseSetHome {
		m.setHome()
		return
	}
	switch r.Name {
	case responseHomeBlockEvent:
		m.homeBlockEvent(r.Data)
		return
	case responsePlaySound, responseEmitVibration, responseEmitParticle:
		m.respondEffect(r)
		return
	case responseDropItem:
		m.respondDropItem(r)
		return
	}
	m.rt.Log.Debug("mob event response not run", "type", m.typ, "response", r.Name)
}

// Trigger runs an event on another subject: self, and the block subject (the engine runs it
// on the block at Apply, BlockEventEnv). The other subjects are not hooked up yet.
func (m *Mob) Trigger(t *definition.Trigger, ctx definition.Tester, g *definition.Guard) {
	if g == nil {
		// A trigger that starts its own chain of events.
		g = &definition.Guard{}
	}
	switch t.Target {
	case definition.SubjectSelf:
		m.inst.Trigger(t.Event, ctx, g)
	case definition.SubjectBlock:
		if c, ok := ctx.(tester); ok && c.hasPos {
			m.do(op{kind: opBlockEvent, pos: c.pos, name: t.Event})
		}
	}
}

// Molang evaluates a property default or set_property value (molang.go) for this mob.
func (m *Mob) Molang(expr string, _ definition.Tester) (definition.Value, bool) {
	e, err := parseMolang(expr)
	if err != nil {
		m.rt.Log.Debug("mob molang", "type", m.typ, "expr", expr, "err", err)
		return definition.Value{}, false
	}
	return definition.Value{Number: e.eval(m)}, true
}

// resolver is the component.Resolver of one mob.
type resolver struct{ m *Mob }

// Sound is a level sound event's number by name, as BDS 1.26.60 numbers them.
func (r resolver) Sound(name string) int {
	if n, ok := r.m.rt.sounds[strings.TrimPrefix(name, "minecraft:")]; ok {
		return n
	}
	return behavior.NoSound
}

// DamageCause names BDS's actor damage causes the goals use.
func (resolver) DamageCause(name string) (int, bool) { return DamageCauseNamed(name) }

// DamageCauseNamed is the number of the damage cause with a name, such as entity_attack.
func DamageCauseNamed(name string) (int, bool) {
	c, ok := damageCauses[name]
	return c, ok
}

// damageCauses are BDS's ActorDamageCause numbers by JSON name.
var damageCauses = map[string]int{
	"none": -1, "override": 0, "contact": 1, "entity_attack": 2, "projectile": 3, "suffocation": 4,
	"fall": 5, "fire": 6, "fire_tick": 7, "lava": 8, "drowning": 9, "block_explosion": 10,
	"entity_explosion": 11, "void": 12, "self_destruct": 13, "magic": 14, "wither": 15,
	"starve": 16, "anvil": 17, "thorns": 18, "falling_block": 19, "piston": 20,
	"fly_into_wall": 21, "magma": 22, "fireworks": 23, "lightning": 24, "charging": 25,
	"temperature": 26, "freezing": 27, "stalactite": 28, "stalagmite": 29, "ram_attack": 30,
	"sonic_boom": 31, "campfire": 32, "soul_campfire": 33, "mace_smash": 34, "all": 35,
}

func (r resolver) Tester(self, other behavior.Actor, pos *behavior.Pos) definition.Tester {
	t := tester{m: r.m, self: self, other: other}
	if pos != nil {
		t.pos, t.hasPos = *pos, true
	}
	return t
}

// HoldsItem reports a player holding one of the items in its main hand or offhand, for tempt
// and the other goals that follow an item. Mobs hold nothing yet.
func (resolver) HoldsItem(a behavior.Actor, items []string) bool {
	p, ok := a.(PlayerInfo)
	if !ok {
		return false
	}
	var buf [2]string
	held := p.Equipment("main_hand", buf[:0])
	held = p.Equipment("offhand", held)
	for _, h := range held {
		if slices.ContainsFunc(items, func(d string) bool { return ns(d) == h }) {
			return true
		}
	}
	return false
}

// Molang compiles an expression (molang.go). It is evaluated for the mob the resolver is for:
// every Molang the components hold is about the mob itself.
func (r resolver) Molang(expr string) (func(behavior.Mob) float32, bool) {
	e, err := parseMolang(expr)
	if err != nil {
		r.m.rt.Log.Debug("mob molang", "type", r.m.typ, "expr", expr, "err", err)
		return nil, false
	}
	return molangFunc{e: e, m: r.m}.eval, true
}

func (m *Mob) tester(other behavior.Actor) tester { return tester{m: m, self: m, other: other} }

// tester runs the filter tests (more in tests.go). A test it does not know fails, as if its
// subject could not answer; the audit will port the rest from BDS.
type tester struct {
	m           *Mob
	self, other behavior.Actor
	// pos is the block subject, when hasPos is set.
	pos    behavior.Pos
	hasPos bool
}

func (t tester) subject(s definition.Subject) behavior.Actor {
	switch s {
	case definition.SubjectSelf:
		return t.self
	case definition.SubjectOther, definition.SubjectDamager:
		return t.other
	case definition.SubjectPlayer:
		if t.other != nil && t.other.IsPlayer() {
			return t.other
		}
	case definition.SubjectTarget:
		if t.m.target != behavior.NoID && t.m.v.r != nil {
			return t.m.rt.Env.Actor(t.m.v.r, t.m.target)
		}
	}
	return nil
}

// Test runs one filter test.
func (t tester) Test(test *definition.Test) (pass, resolved bool) {
	if test.Subject == definition.SubjectBlock {
		return t.blockTest(test)
	}
	a := t.subject(test.Subject)
	if a == nil {
		return false, false
	}
	// State components see the mob as stateMob; its tests are about the mob itself.
	if sm, ok := a.(stateMob); ok {
		a = sm.Mob
	}
	// The mob itself is read live; another mob through its snapshot, as it may be thinking
	// on another core.
	m, _ := a.(*Mob)
	s, _ := a.(*Snapshot)
	if m != nil {
		s = nil
	}
	switch test.Name {
	case "is_family":
		v := rawString(test.Value)
		return definition.CompareBool(test.Operator, slices.Contains(families(a), v), true), true
	case "has_component":
		if name, ok := strings.CutPrefix(ns(rawString(test.Value)), effectComponent); ok && m != nil {
			return definition.CompareBool(test.Operator, m.hasEffectNamed(name), rawBool(test.Value)), true
		}
		var comps definition.Group
		switch {
		case m != nil:
			comps = m.inst.Components()
		case s != nil:
			comps = s.comps
		}
		// An actor with no mob definition here (a player) has none of these components: nil
		// map, so "not" passes. Matters for piglins, whose angry filters test the target.
		_, has := comps[ns(rawString(test.Value))]
		return definition.CompareBool(test.Operator, has, rawBool(test.Value)), true
	case "in_water":
		v := m != nil && m.InWater() || s != nil && s.inWater || playerInWater(a, m, s)
		return definition.CompareBool(test.Operator, v, rawBool(test.Value)), true
	case "in_water_or_rain":
		v := m != nil && m.Wet() || s != nil && s.inWater
		return definition.CompareBool(test.Operator, v, rawBool(test.Value)), true
	case "is_underwater":
		v := m != nil && m.UnderWater() || s != nil && s.underWater
		return definition.CompareBool(test.Operator, v, rawBool(test.Value)), true
	case "in_lava":
		v := m != nil && m.InLava() || s != nil && s.inLava
		return definition.CompareBool(test.Operator, v, rawBool(test.Value)), true
	case "on_ground":
		v := m != nil && m.OnGround() || s != nil && s.onGround || playerOnGround(a, m, s)
		return definition.CompareBool(test.Operator, v, rawBool(test.Value)), true
	case "has_target":
		return definition.CompareBool(test.Operator, a.Target() != behavior.NoID, rawBool(test.Value)), true
	case "is_baby":
		return definition.CompareBool(test.Operator, a.Flag(behavior.FlagBaby), rawBool(test.Value)), true
	case "is_daytime":
		return definition.CompareBool(test.Operator, t.m.v.r != nil && t.m.rt.Env.SkyDarken(t.m.v.r) < 4, rawBool(test.Value)), true
	case "is_difficulty":
		want, ok := difficulties[rawString(test.Value)]
		return ok && definition.Compare(test.Operator, t.m.rt.Env.Difficulty(), want), true
	case "actor_health":
		switch {
		case m != nil:
			return definition.Compare(test.Operator, m.hp.Value(), rawFloat(test.Value)), true
		case s != nil:
			return definition.Compare(test.Operator, s.health, rawFloat(test.Value)), true
		}
		if h, ok := a.(healthActor); ok {
			return definition.Compare(test.Operator, h.Health(), rawFloat(test.Value)), true
		}
		return false, true
	case "bool_property", "enum_property", "int_property", "float_property":
		// Another mob's properties are not in its snapshot yet: those tests fail.
		return t.property(test, m)
	}
	return t.more(test, a, m, s)
}

func (t tester) property(test *definition.Test, m *Mob) (bool, bool) {
	if m == nil {
		return false, true
	}
	v, ok := m.inst.Property(rawString(test.Domain))
	if !ok {
		return false, true
	}
	switch test.Name {
	case "bool_property":
		return definition.CompareBool(test.Operator, v.Number != 0, rawBool(test.Value)), true
	case "enum_property":
		eq := v.String == rawString(test.Value)
		return definition.CompareBool(test.Operator, eq, true), true
	}
	return definition.Compare(test.Operator, v.Number, rawFloat(test.Value)), true
}

var difficulties = map[string]int32{"peaceful": 0, "easy": 1, "normal": 2, "hard": 3}

// families are an actor's type families: a mob's from its definition, "player" for players.
func families(a behavior.Actor) []string {
	if m, ok := a.(*Mob); ok {
		return m.families
	}
	if s, ok := a.(*Snapshot); ok {
		return s.families
	}
	if a.IsPlayer() {
		return []string{"player", "mob"}
	}
	if f, ok := a.(Familied); ok {
		return f.Families()
	}
	return nil
}

// Familied is an actor that is not a mob or player but has type families the filters read:
// a lightning bolt is "lightning".
type Familied interface {
	Families() []string
}

func ns(name string) string {
	if strings.Contains(name, ":") {
		return name
	}
	return "minecraft:" + name
}

func rawString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// rawBool is a test's value, true when it has none.
func rawBool(raw json.RawMessage) bool {
	if raw == nil {
		return true
	}
	var b bool
	if json.Unmarshal(raw, &b) == nil {
		return b
	}
	return true
}

func rawFloat(raw json.RawMessage) float32 {
	var f float32
	_ = json.Unmarshal(raw, &f)
	return f
}

// MoveControl implements behavior.MoveController: the move control's max turn.
func (m *Mob) MoveControl() (maxTurn float32, ok bool) { return m.ctl.MaxTurn, m.hasMove }

// SetBodyYaw implements behavior.MoveController.
func (m *Mob) SetBodyYaw(yaw float32) { m.bodyYaw = yaw }

// WantedPos implements behavior.Circler: the move control's wanted position.
func (m *Mob) WantedPos() behavior.Vec3 { return m.ctl.Wanted }

// HorizontalCollision implements behavior.Swooper: HorizontalCollisionFlagComponent, a
// collision on x or z in the last move.
func (m *Mob) HorizontalCollision() bool {
	return m.body.HorizontalCollision[0] || m.body.HorizontalCollision[1]
}

// WasHurt implements behavior.Swooper: hurt between the last two base ticks.
func (m *Mob) WasHurt() bool { return m.wasHurt }

// Small hooks single goals need.

// Jump implements behavior.Celebrator: the jump control jumps this tick.
func (m *Mob) Jump() { m.jump.Jumping = true }

// Remove implements behavior.Silverfish: the mob leaves the level without dying,
// so it drops nothing; its entity goes when its tick is applied.
func (m *Mob) Remove() { m.despawned = true }

// Carried implements behavior.Begger: the item a player holds in its main hand. Only players
// are asked; any other actor carries nothing.
func (m *Mob) Carried(a behavior.Actor) (string, bool) {
	p, ok := a.(PlayerInfo)
	if !ok {
		return "", false
	}
	var buf [1]string
	held := p.Equipment("main_hand", buf[:0])
	if len(held) == 0 || held[0] == "" {
		return "", false
	}
	return held[0], true
}

// target_when_pushed's hook (behavior.Pushable). BDS 1.26.60's push gives the
// pushed entity PushedByComponent with the pusher's ID before the push lands;
// RemoveFromAllEntitiesSystem<PushedByComponent> takes it off every entity once a tick.
// Pushes run in Apply here, so the goals read the push in the mob's next think, and the
// component goes once they have run.

// PushedBy implements behavior.Pushable.
func (m *Mob) PushedBy() (behavior.ID, bool) { return m.pushedBy, m.hasPushedBy }

// ClearPushedBy implements behavior.Pushable.
func (m *Mob) ClearPushedBy() { m.hasPushedBy = false }

// PushedBy implements state.PushWorld: it names the pusher on a pushed mob.
func (pushWorld) PushedBy(a, by behavior.Actor) {
	if o := mobOf(a); o != nil {
		o.pushedBy, o.hasPushedBy = by.ID(), true
	}
}

// What random_search_and_dig needs of a mob (behavior.GroundDigger): the sniffer walks to
// a patch of dirt, digs, and brings up an item of a loot table.

// defaultDigBlocks is the ground a dig goal without target_blocks digs in. BDS's own list
// is two dirt block tags and five more blocks, which were not read; this is the dirt
// family. The sniffer names its own blocks, so nothing vanilla uses it.
var defaultDigBlocks = []string{
	blockname.Dirt, blockname.CoarseDirt, blockname.GrassBlock, blockname.Podzol,
	blockname.DirtWithRoots, blockname.MossBlock, blockname.Mud, blockname.MuddyMangroveRoots,
}

// ActorRotation implements behavior.GroundDigger: the mob's pitch and yaw.
func (m *Mob) ActorRotation() (pitch, yaw float32) { return m.pitch, m.yaw }

// SpawnLoot implements behavior.GroundDigger: the table is rolled and its items spawn at p
// at Apply. It reports that something will come up whenever a table is named, since the
// roll is not known while the mob thinks.
func (m *Mob) SpawnLoot(table string, p behavior.Vec3) bool {
	if table == "" {
		return false
	}
	m.do(op{kind: opDropLoot, name: table, at: p, id: behavior.NoID, n: -1})
	return true
}

// DefaultDigBlock implements behavior.GroundDigger.
func (m *Mob) DefaultDigBlock(b behavior.Block) bool {
	return slices.Contains(defaultDigBlocks, b.Name)
}

// The hooks of jump_around_target (behavior.Jumper, the breeze) and jump_to_block
// (behavior.BlockJumper, the frog and goat). In BDS 1.26.60 these goals write the mob's
// collision box directly: the movement then moves that box and
// takes the position from it, so a shrunk box lasts until the goal puts the old size back.
// Helix rebuilds the box from the mob's size after each move unless a goal set its own.

// boxSlack is how far a box's size may be off the mob's size and still count as its own.
const boxSlack = 1e-4

// DiscardFriction implements behavior.Jumper: DiscardFrictionFlagComponent.
func (m *Mob) DiscardFriction() bool { return m.body.DiscardFriction }

// SetDiscardFriction implements behavior.Jumper.
func (m *Mob) SetDiscardFriction(on bool) { m.body.DiscardFriction = on }

// SetBox implements behavior.Jumper. The position follows at the next move.
func (m *Mob) SetBox(b behavior.Box) {
	m.body.Box = b
	w, h := b.Max.X-b.Min.X, b.Max.Y-b.Min.Y
	m.customBox = absf(w-m.body.Width) > boxSlack || absf(h-m.body.Height) > boxSlack
}

// LastHurtTime implements behavior.Jumper: the tick of the last
// hurt that landed.
func (m *Mob) LastHurtTime() uint64 { return m.hurtAt }

// InHurtTime reports that a hurt was so recent that only a bigger one counts.
func (m *Mob) InHurtTime() bool { return m.hurtTime > 0 }

// NodeType implements behavior.BlockJumper: the pathfinder's isFree for a 1x1x1 box.
func (m *Mob) NodeType(from, p behavior.Pos) path.NodeType {
	if m.finder == nil {
		return path.NodeBlocked
	}
	pf := pathfinder{m}
	s := pf.settings()
	asPlainWalker(s)
	return m.finder.NodeType(pathWorld{&m.v}, s, pf.flags(), from, p, path.Pos{X: 1, Y: 1, Z: 1})
}

func absf(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
