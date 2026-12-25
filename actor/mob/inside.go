package mob

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/entity/physics"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/actor/mob/dragon"

	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
)

// Bare says what InsideMob makes a mob from.
type Bare struct {
	// Type is the entity type, which gives the mob its eye and head points; "" for none.
	Type string
	// ID is the mob's ID, which also seeds its random.
	ID behavior.ID
	// Runtime is what the mob shares with others; nil for a mob that asks nothing of it.
	Runtime *Runtime
	// Region is the region the mob looks at, nil for none.
	Region *world.Region
}

// Inside is the private state and steps of one mob, for tests in test/ that start in a state the
// game reaches only by playing. The pointers are to the mob's own fields.
type Inside struct {
	// Body is the mob's body and Flags its actor flags.
	Body  *physics.Body
	Flags *path.ActorFlags
	// States are the definition's state components, nil at first.
	States **state.Set
	// Health, Movement, Knockback and FollowRange are its attributes.
	Health, Movement, Knockback, FollowRange *attribute.Instance
	// UnderwaterSpeed is its speed in water in blocks a tick, 0 for none.
	UnderwaterSpeed *float32
	// Scale is what its definition size is multiplied by; Pitch and HeadYaw are in degrees.
	Scale, Pitch, HeadYaw *float32
	// ShulkerPeek is how far open a shulker's shell is, 0 to 1, and ShulkerFace the face it sticks to.
	ShulkerPeek *float32
	ShulkerFace *uint8
	// PlayerHitTime is the ticks left in which its last hit counts as a player's.
	PlayerHitTime *int32
	// LeftVehicle is the vehicle it got off and still touches, NoID for none.
	LeftVehicle *behavior.ID
	// Pusher is how the push of mobs sees the actors around this one.
	Pusher state.PushWorld
	// StateActor is the mob as its state components see it, and StateTester their tester of two
	// such actors, the second nil for none.
	StateActor  behavior.Actor
	StateTester func(self, other behavior.Actor) definition.Tester

	// SetSize gives it a definition size, Rescale fits its box to a changed scale, and FitShulkerBox
	// fits a shulker's to its shell.
	SetSize       func(w, h float32)
	Rescale       func()
	FitShulkerBox func()
	// SetHealthRange sets the full health a component gives.
	SetHealthRange func(full float32)
	// SlowInBlocks slows it by the blocks its box is in.
	SlowInBlocks func()
	// TouchesMaterial reports a block of the material in the box.
	TouchesMaterial func(b path.Box, m path.Material) bool
	// PathStep is how high its path may step up, PathTarget where a path to an actor leads, and
	// PathSettings what its pathfinder is told.
	PathStep     func() float32
	PathTarget   func(a behavior.Actor) behavior.Vec3
	PathSettings func() *path.Settings
	// WaterSplash and LavaSplash are its getting into water and lava, given how wet it was before.
	WaterSplash func(wasIn bool)
	LavaSplash  func(was Wet)
	// Queued is what it asked for and Apply has not done yet; ClearQueued forgets it.
	Queued      func() []Queued
	ClearQueued func()
}

// QueuedKind is what a Queued asks for.
type QueuedKind uint8

const (
	// QueuedOther is anything the other kinds are not.
	QueuedOther QueuedKind = iota
	// QueuedSound is a level sound event, its number in Data.
	QueuedSound
	// QueuedSplash is the splash sound, its data in Data.
	QueuedSplash
	// QueuedGameEvent is a game event, named by Name.
	QueuedGameEvent
)

// Queued is one thing a mob asked for while it thought.
type Queued struct {
	Kind QueuedKind
	// Data and Name are what the kind says, else zero.
	Data int32
	Name string
	// At is where it happens.
	At behavior.Vec3
}

// queued is what the mob's queue holds, for tests.
func (m *Mob) queued() []Queued {
	kinds := map[opKind]QueuedKind{opSound: QueuedSound, opSplash: QueuedSplash, opGameEvent: QueuedGameEvent}
	all := make([]Queued, 0, len(m.ops))
	for _, o := range m.ops {
		all = append(all, Queued{Kind: kinds[o.kind], Data: o.n, Name: o.name, At: o.at})
	}
	return all
}

// InsideMob gives the engine's own tests a mob in no world with nothing read from a definition,
// thinking, so what it asks for is queued. A Key that is not valid gets nil and an empty Inside.
func InsideMob(k inside.Key, b Bare) (*Mob, Inside) {
	if !k.Valid() {
		return nil, Inside{}
	}
	m := &Mob{
		typ: b.Type, id: b.ID, rt: b.Runtime, scale: 1, thinking: true, rnd: NewRandom(uint64(b.ID)), //nolint:gosec // any seed does
		class: classOf(b.Type),
		hp:    newHealth(defaultHealth), speedAttr: newMovement(), knockback: newKnockback(), followRange: newFollowRange(),
	}
	m.ride.vehicle, m.ride.left = behavior.NoID, behavior.NoID
	m.v = view{r: b.Region, m: m, rnd: m.rnd}
	if b.Runtime != nil {
		m.v.blocks = b.Runtime.Blocks
	}
	self := stateMob{m}
	m.selfTester = tester{m: m, self: self}
	return m, Inside{
		Body: &m.body, Flags: &m.flags, States: &m.states,
		Health: &m.hp, Movement: &m.speedAttr, Knockback: &m.knockback, FollowRange: &m.followRange,
		UnderwaterSpeed: &m.underwaterSpeed, Scale: &m.scale, Pitch: &m.pitch, HeadYaw: &m.headYaw,
		ShulkerPeek: &m.shulker.Peek, ShulkerFace: &m.shulker.Face,
		PlayerHitTime: &m.playerHitTime, LeftVehicle: &m.ride.left,
		Pusher: pushWorld{m}, StateActor: self, StateTester: m.stateTester,
		SetSize: m.setSize, Rescale: m.rescale, FitShulkerBox: m.fitShulkerBox, SetHealthRange: m.setHealthRange,
		SlowInBlocks: m.blockSlowdown, TouchesMaterial: physWorld{&m.v}.ContainsMaterial,
		PathStep: m.pathStep, PathTarget: m.pathTarget, PathSettings: pathfinder{m}.settings,
		WaterSplash: m.waterSplash, LavaSplash: m.lavaSplash,
		Queued: m.queued, ClearQueued: func() { m.ops = m.ops[:0] },
	}
}

// InsideTester gives the engine's own tests the two actors a state components' tester
// (Inside.StateTester) is about. ok is false for another tester and for a Key that is not valid.
func InsideTester(k inside.Key, t definition.Tester) (self, other behavior.Actor, ok bool) {
	s, ok := t.(tester)
	if !ok || !k.Valid() {
		return nil, nil, false
	}
	return s.self, s.other, true
}

// InsideSpawnBonus gives the engine's own tests the ID of the random spawn bonus's modifiers, the
// zero ID for a Key that is not valid.
func InsideSpawnBonus(k inside.Key) attribute.UUID {
	if !k.Valid() {
		return attribute.UUID{}
	}
	return spawnBonusID
}

// DragonInside is the private state and flight of an ender dragon.
type DragonInside struct {
	// View is the dragon as its goals see it.
	View behavior.Dragon
	// Nodes is its node graph. MiddleRing is the first node of the middle ring: those before it are
	// the outer ring's. Links reports that node a links to node b.
	Nodes      []behavior.Pos
	MiddleRing int
	Links      func(a, b int) bool
	// Growl is the ticks to its next growl.
	Growl *int32
	// Path appends the nodes from one to another to dst, then final when hasFinal; ClosestNode is the
	// node nearest a point.
	Path        func(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool) []behavior.Pos
	ClosestNode func(x, y, z int32) int
	// Fly and Sounds are its flight and its sounds of one tick.
	Fly, Sounds func()
	// Head, Neck and Body are the boxes of those parts, and Wing the one of the wing on a side, 1 or -1.
	Head, Neck, Body func() behavior.Box
	Wing             func(side float32) behavior.Box
}

// InsideDragon makes m, from InsideMob, an ender dragon with so many end crystals left and a node
// graph that is built, all its nodes at the origin. A Key that is not valid gets an empty DragonInside.
func InsideDragon(k inside.Key, m *Mob, crystals int32) DragonInside {
	if !k.Valid() {
		return DragonInside{}
	}
	m.drag = &dragonState{turnSpeed: dragonTurnSpeed, heal: behavior.NoID, crystals: crystals, graph: dragon.Graph{Built: true, Loaded: true}}
	return DragonInside{
		View: dragonView{m}, Nodes: m.drag.graph.Nodes[:], MiddleRing: dragon.MiddleRing,
		Links: dragon.Linked,
		Growl: &m.drag.growl, Path: m.dragonPath, ClosestNode: m.closestNode, Fly: m.dragonFly, Sounds: m.dragonSounds,
		Head: func() behavior.Box { p := m.dragonPose(); return p.Head() },
		Neck: func() behavior.Box { p := m.dragonPose(); return p.Neck() },
		Body: func() behavior.Box { p := m.dragonPose(); return p.Body() },
		Wing: func(side float32) behavior.Box { p := m.dragonPose(); return p.Wing(side) },
	}
}
