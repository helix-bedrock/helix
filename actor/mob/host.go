package mob

import (
	"slices"
	"strings"
	"sync"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/difficulty"
	"github.com/helix-bedrock/entity/family"
	"github.com/helix-bedrock/entity/filtername"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix/actor/mob/molang"
	"github.com/helix-bedrock/helix/game/item"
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
	case responseStopMovement:
		m.respondStopMovement(r)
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
	e, err := molang.Parse(expr)
	if err != nil {
		m.rt.Log.Debug("mob molang", "type", m.typ, "expr", expr, "err", err)
		return definition.Value{}, false
	}
	return definition.Value{Number: m.EvalMolang(e)}, true
}

// resolver is the component.Resolver of one mob.
type resolver struct{ m *Mob }

// Sound is a level sound event's number by name, as BDS 1.26.60 numbers them.
func (r resolver) Sound(name string) int {
	if n, ok := r.m.rt.sounds[identifier.Short(name)]; ok {
		return n
	}
	return behavior.NoSound
}

// DamageCause names BDS's actor damage causes the goals use.
func (resolver) DamageCause(name string) (int, bool) { return DamageCauseNamed(name) }

// DamageCauseNamed is the number of the damage cause with a name, such as entity_attack.
func DamageCauseNamed(name string) (int, bool) {
	if name == commandword.None {
		return CauseNone, true
	}
	if c := slices.Index(damageCauses[:], name); c >= 0 {
		return c, true
	}
	return 0, false
}

// The damage causes, by the number BDS sends and saves; CauseNone is no cause.
const (
	CauseNone = iota - 1
	// CauseOverride is damage without a cause of its own.
	CauseOverride
	// CauseContact is touching a cactus or a berry bush.
	CauseContact
	// CauseEntityAttack is a hit of an entity.
	CauseEntityAttack
	// CauseProjectile is a projectile.
	CauseProjectile
	// CauseSuffocation is a block around the head.
	CauseSuffocation
	// CauseFall is a fall.
	CauseFall
	// CauseFire is standing in fire.
	CauseFire
	// CauseFireTick is burning.
	CauseFireTick
	// CauseLava is lava.
	CauseLava
	// CauseDrowning is having no air.
	CauseDrowning
	// CauseBlockExplosion is an exploding block.
	CauseBlockExplosion
	// CauseEntityExplosion is an exploding entity.
	CauseEntityExplosion
	// CauseVoid is the void.
	CauseVoid
	// CauseSelfDestruct is /kill.
	CauseSelfDestruct
	// CauseMagic is a potion or a spell.
	CauseMagic
	// CauseWither is the wither effect.
	CauseWither
	// CauseStarve is hunger.
	CauseStarve
	// CauseAnvil is an anvil.
	CauseAnvil
	// CauseThorns is the Thorns enchantment.
	CauseThorns
	// CauseFallingBlock is a falling block.
	CauseFallingBlock
	// CausePiston is a piston.
	CausePiston
	// CauseFlyIntoWall is flying into a wall.
	CauseFlyIntoWall
	// CauseMagma is a magma block.
	CauseMagma
	// CauseFireworks is a firework.
	CauseFireworks
	// CauseLightning is lightning.
	CauseLightning
	// CauseCharging is the charging cause.
	CauseCharging
	// CauseTemperature is the temperature cause.
	CauseTemperature
	// CauseFreezing is powder snow.
	CauseFreezing
	// CauseStalactite is a falling stalactite.
	CauseStalactite
	// CauseStalagmite is landing on a stalagmite.
	CauseStalagmite
	// CauseRamAttack is a goat's ram.
	CauseRamAttack
	// CauseSonicBoom is a warden's boom.
	CauseSonicBoom
	// CauseCampfire is a campfire.
	CauseCampfire
	// CauseSoulCampfire is a soul campfire.
	CauseSoulCampfire
	// CauseMaceSmash is a mace from high up.
	CauseMaceSmash
	// CauseAll is every cause, in filters.
	CauseAll
)

// damageCauses are the names of the damage causes in entity files and commands, by number.
var damageCauses = [...]string{
	CauseOverride:        commandword.Override,
	CauseContact:         commandword.Contact,
	CauseEntityAttack:    commandword.EntityAttack,
	CauseProjectile:      commandword.Projectile,
	CauseSuffocation:     commandword.Suffocation,
	CauseFall:            commandword.Fall,
	CauseFire:            commandword.Fire,
	CauseFireTick:        commandword.FireTick,
	CauseLava:            commandword.Lava,
	CauseDrowning:        commandword.Drowning,
	CauseBlockExplosion:  commandword.BlockExplosion,
	CauseEntityExplosion: commandword.EntityExplosion,
	CauseVoid:            commandword.Void,
	CauseSelfDestruct:    commandword.SelfDestruct,
	CauseMagic:           commandword.Magic,
	CauseWither:          commandword.Wither,
	CauseStarve:          commandword.Starve,
	CauseAnvil:           commandword.Anvil,
	CauseThorns:          commandword.Thorns,
	CauseFallingBlock:    commandword.FallingBlock,
	CausePiston:          commandword.Piston,
	CauseFlyIntoWall:     commandword.FlyIntoWall,
	CauseMagma:           commandword.Magma,
	CauseFireworks:       commandword.Fireworks,
	CauseLightning:       commandword.Lightning,
	CauseCharging:        commandword.Charging,
	CauseTemperature:     commandword.Temperature,
	CauseFreezing:        commandword.Freezing,
	CauseStalactite:      commandword.Stalactite,
	CauseStalagmite:      commandword.Stalagmite,
	CauseRamAttack:       commandword.RamAttack,
	CauseSonicBoom:       commandword.SonicBoom,
	CauseCampfire:        commandword.Campfire,
	CauseSoulCampfire:    commandword.SoulCampfire,
	CauseMaceSmash:       commandword.MaceSmash,
	CauseAll:             commandword.All,
}

// testers are the testers the goals' filters run with. A goal that looks for a target filters
// every entity in reach, so they are used again; one lent out is not shared, so a test may run
// another filter.
var testers = sync.Pool{New: func() any { return new(tester) }}

// Eval runs a goal's filter. The tester is emptied before it goes back, so it keeps no entity.
func (r resolver) Eval(f *definition.Filter, self, other behavior.Actor, pos *behavior.Pos) bool {
	t := testers.Get().(*tester) //nolint:forcetypeassert,errcheck // the pool holds nothing else
	*t = tester{m: r.m, self: self, other: other}
	if pos != nil {
		t.pos, t.hasPos = *pos, true
	}
	ok := f.Eval(t)
	*t = tester{}
	testers.Put(t)
	return ok
}

// blockTester is the filter context of the mob alone, with the block at p as the block subject.
func (m *Mob) blockTester(p behavior.Pos) tester {
	return tester{m: m, self: m, pos: p, hasPos: true}
}

// ItemNamed implements component.Resolver.
func (resolver) ItemNamed(name string) string {
	now, _ := item.Named(name)
	return now
}

// HoldsItem reports a player holding one of the items in its main hand or offhand, for tempt
// and the other goals that follow an item. Mobs hold nothing yet.
func (r resolver) HoldsItem(a behavior.Actor, items []string) bool {
	p, ok := a.(PlayerInfo)
	if !ok {
		return false
	}
	for _, h := range r.m.heldItems(p, filtername.DomainMainHand, filtername.DomainOffhand) {
		if slices.Contains(items, h) {
			return true
		}
	}
	return false
}

// Molang compiles an expression (molang.go). It is evaluated for the mob the resolver is for:
// every Molang the components hold is about the mob itself.
func (r resolver) Molang(expr string) (func(behavior.Mob) float32, bool) {
	e, err := molang.Parse(expr)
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
	case filtername.IsFamily:
		v := test.Text()
		return definition.CompareBool(test.Operator, slices.Contains(families(a), v), true), true
	case filtername.HasComponent:
		if name, ok := strings.CutPrefix(ns(test.Text()), effectComponent); ok && m != nil {
			return definition.CompareBool(test.Operator, m.hasEffectNamed(name), test.Bool()), true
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
		_, has := comps[ns(test.Text())]
		return definition.CompareBool(test.Operator, has, test.Bool()), true
	case filtername.InWater:
		v := m != nil && m.InWater() || s != nil && s.inWater || playerInWater(a, m, s)
		return definition.CompareBool(test.Operator, v, test.Bool()), true
	case filtername.InWaterOrRain:
		v := m != nil && m.Wet() || s != nil && s.inWater
		return definition.CompareBool(test.Operator, v, test.Bool()), true
	case filtername.IsUnderwater:
		v := m != nil && m.UnderWater() || s != nil && s.underWater
		return definition.CompareBool(test.Operator, v, test.Bool()), true
	case filtername.InLava:
		v := m != nil && m.InLava() || s != nil && s.inLava
		return definition.CompareBool(test.Operator, v, test.Bool()), true
	case filtername.OnGround:
		v := m != nil && m.OnGround() || s != nil && s.onGround || playerOnGround(a, m, s)
		return definition.CompareBool(test.Operator, v, test.Bool()), true
	case filtername.HasTarget:
		return definition.CompareBool(test.Operator, a.Target() != behavior.NoID, test.Bool()), true
	case filtername.IsBaby:
		return definition.CompareBool(test.Operator, a.Flag(behavior.FlagBaby), test.Bool()), true
	case filtername.IsDaytime:
		return definition.CompareBool(test.Operator, t.m.v.r != nil && t.m.rt.Env.SkyDarken(t.m.v.r) < 4, test.Bool()), true
	case filtername.IsDifficulty:
		want, ok := difficulty.Parse(test.Text())
		if test.Text() == "" { // the wither skeleton's file writes the number
			want, ok = difficulty.Level(test.Float()), true
		}
		return ok && definition.Compare(test.Operator, t.m.rt.Env.Difficulty(), int32(want)), true
	case filtername.ActorHealth:
		switch {
		case m != nil:
			return definition.Compare(test.Operator, m.hp.Value(), test.Float()), true
		case s != nil:
			return definition.Compare(test.Operator, s.health, test.Float()), true
		}
		if h, ok := a.(healthActor); ok {
			return definition.Compare(test.Operator, h.Health(), test.Float()), true
		}
		return false, true
	case filtername.BoolProperty, filtername.EnumProperty, filtername.IntProperty, filtername.FloatProperty:
		// Another mob's properties are not in its snapshot yet: those tests fail.
		return t.property(test, m)
	}
	return t.more(test, a, m, s)
}

func (t tester) property(test *definition.Test, m *Mob) (bool, bool) {
	if m == nil {
		return false, true
	}
	v, ok := m.inst.Property(test.DomainText())
	if !ok {
		return false, true
	}
	switch test.Name {
	case filtername.BoolProperty:
		return definition.CompareBool(test.Operator, v.Number != 0, test.Bool()), true
	case filtername.EnumProperty:
		eq := v.String == test.Text()
		return definition.CompareBool(test.Operator, eq, true), true
	}
	return definition.Compare(test.Operator, v.Number, test.Float()), true
}

// families are an actor's type families: a mob's from its definition, "player" for players.
func families(a behavior.Actor) []string {
	if m, ok := a.(*Mob); ok {
		return m.families
	}
	if s, ok := a.(*Snapshot); ok {
		return s.families
	}
	if a.IsPlayer() {
		return []string{family.Player, family.Mob}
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
	return identifier.Full(name)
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
	held := m.heldItems(p, filtername.DomainMainHand)
	if len(held) == 0 || held[0] == "" {
		return "", false
	}
	return held[0], true
}

// heldItems is what p holds in the slots of domains (filtername's Domain words), in the mob's
// scratch list: it is good until the next call. The goals ask it of every player near on
// every check, so it allocates nothing once the list has grown.
func (m *Mob) heldItems(p PlayerInfo, domains ...string) []string {
	held := m.heldScratch[:0]
	for _, d := range domains {
		held = p.Equipment(d, held)
	}
	m.heldScratch = held
	return held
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
		if own := o.class.touched; own != nil && !o.Dead() {
			own(o, by)
		}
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

// HurtSwallowed reports whether the hurt time took the last hurt whole: it did no damage, and still
// counts as a hit that landed for whoever dealt it. Runs: Apply.
func (m *Mob) HurtSwallowed() bool { return m.hurtSwallowed }

// NodeType implements behavior.BlockJumper: the pathfinder's isFree for a 1x1x1 box.
func (m *Mob) NodeType(from, p behavior.Pos) path.NodeType {
	if m.finder == nil {
		return path.NodeBlocked
	}
	pf := pathfinder{m}
	s := pf.settings()
	AsPlainWalker(s)
	return m.finder.NodeType(pathWorld{&m.v}, s, pf.flags(), from, p, path.Pos{X: 1, Y: 1, Z: 1})
}

func absf(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// Strength implements behavior.Avoider: minecraft:strength's value, what a wolf fears a llama by.
func (m *Mob) Strength() (int32, bool) {
	if m.strengthDef == nil {
		return 0, false
	}
	return m.lookupInt(dataStrength)
}

// GroupSize implements behavior.Avoider: the last count of minecraft:group_size, 1 without it. Piglins
// and hoglins flee from each other when theirs is the smaller.
func (m *Mob) GroupSize() int32 {
	if m.states == nil || m.states.GroupSize == nil {
		return 1
	}
	return max(m.states.GroupSize.Count(), 1)
}

// Strength implements behavior.Avoider.
func (s *Snapshot) Strength() (int32, bool) { return s.strength, s.hasStrength }

// GroupSize implements behavior.Avoider.
func (s *Snapshot) GroupSize() int32 { return s.group }

var (
	_ behavior.Avoider = (*Mob)(nil)
	_ behavior.Avoider = (*Snapshot)(nil)
)
