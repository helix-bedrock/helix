package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// ContextSource is a command source as /execute changes it: the entity it runs as, where,
// facing which way, in which dimension, and the entity its position was taken from. Origin
// is the source that typed the command; its permission level and host stay. Make one with
// NewContextSource and change it with its With methods, which return copies.
type ContextSource struct {
	// origin is the source that typed the command.
	origin command.Source
	// executor is the entity the command runs as (@s): a *Player, an EntityTarget, or nil
	// for the console or a command block.
	executor command.Target
	// pos is where the command runs.
	pos mgl32.Vec3
	// yaw and pitch are the way it faces, in degrees.
	yaw, pitch float32
	// dim is the dimension it runs in.
	dim *world.Dimension
	// posEntity is the entity the position was taken from (at, positioned as), which
	// anchored measures its eyes or feet from; nil once a subcommand sets the position itself.
	posEntity command.Target
	// runOn is the region the command runs on once RunOnExecutor moved it there; nil means
	// the origin's.
	runOn *world.Region
	// run is the function the command is a line of, nil for a command of its own.
	run *functionRun
	// initiator is the player whose dialogue the command comes from (@initiator), nil for none. Only the
	// first subcommand of /execute knows them: what it leads to has none.
	initiator *Player
}

// NewContextSource is the context a source runs a command in, as /execute starts from: the
// source's own entity, position, rotation and dimension. A context
// source is taken apart again, so nested /execute starts from the context it was given.
func NewContextSource(src command.Source) *ContextSource {
	if c, ok := src.(*ContextSource); ok {
		cp := *c
		return &cp
	}
	yaw, pitch := src.Rotation()
	c := &ContextSource{origin: src, pos: src.Position(), yaw: yaw, pitch: pitch, dim: SourceDimension(src)}
	if p, ok := SourcePlayer(src); ok {
		c.executor, c.posEntity = p, p
	}
	if a, ok := src.(*actorSource); ok {
		c.executor, c.posEntity = a.t, a.t
	}
	return c
}

// Origin is the source that typed the command.
func (c *ContextSource) Origin() command.Source { return c.origin }

// Executor is the entity the command runs as, nil for none.
func (c *ContextSource) Executor() command.Target { return c.executor }

// Dimension is the dimension the command runs in; nil when the host has none open.
func (c *ContextSource) Dimension() *world.Dimension { return c.dim }

// PositionEntity is the entity the position was taken from, nil when a subcommand set the
// position itself.
func (c *ContextSource) PositionEntity() command.Target { return c.posEntity }

// WithExecutor is the context running as another entity, as /execute as does; the place
// and rotation stay.
func (c *ContextSource) WithExecutor(t command.Target) *ContextSource {
	cp := *c
	cp.executor, cp.initiator = t, nil
	return &cp
}

// WithPosition is the context moved to a point, taken from an entity's (bound) or not (nil).
func (c *ContextSource) WithPosition(pos mgl32.Vec3, bound command.Target) *ContextSource {
	cp := *c
	cp.pos, cp.posEntity, cp.initiator = pos, bound, nil
	return &cp
}

// WithRotation is the context turned to a yaw and pitch, in degrees.
func (c *ContextSource) WithRotation(yaw, pitch float32) *ContextSource {
	cp := *c
	cp.yaw, cp.pitch, cp.initiator = yaw, pitch, nil
	return &cp
}

// WithDimension is the context in another dimension at a position, no longer taken from
// an entity.
func (c *ContextSource) WithDimension(d *world.Dimension, pos mgl32.Vec3) *ContextSource {
	cp := *c
	cp.dim, cp.pos, cp.posEntity, cp.initiator = d, pos, nil, nil
	return &cp
}

// WithoutInitiator is the context as a condition of /execute sees it, which knows no @initiator.
func (c *ContextSource) WithoutInitiator() *ContextSource {
	cp := *c
	cp.initiator = nil
	return &cp
}

// Name is the executor's name, else the origin's.
func (c *ContextSource) Name() string {
	if c.executor != nil {
		return c.executor.Name()
	}
	return c.origin.Name()
}

// Permission is the origin's command level: running as another entity never changes it. The lines
// of a function all run at the same level, whoever runs it.
func (c *ContextSource) Permission() command.Permission {
	if c.run != nil {
		return functionPermission
	}
	return c.origin.Permission()
}

// Position is where the command runs.
func (c *ContextSource) Position() mgl32.Vec3 { return c.pos }

// Rotation is the way the command faces.
func (c *ContextSource) Rotation() (yaw, pitch float32) { return c.yaw, c.pitch }

// Targets resolves a selector from the context: @s is the executor, distances are measured
// from the context's position, and @e sees the entities of every region.
func (c *ContextSource) Targets(sel command.Selector) []command.Target {
	h, ok := SourceHost(c.origin)
	if !ok {
		return nil
	}
	self, _ := c.executor.(*Player)
	if sel.Kind == command.SelectInitiator {
		if c.initiator == nil {
			return nil
		}
		self = c.initiator
	}
	if sel.Kind == command.SelectSelf && self == nil {
		e, ok := c.executor.(EntityTarget)
		filter := newSelectorFilter(sel, c.dim, c.pos)
		if !ok || !h.matchesEntity(e, &filter) {
			return nil
		}
		return []command.Target{e}
	}
	return h.selectFrom(self, sourceSight(c, sel), c.dim, c.pos, sel)
}

// SourceDimension is the dimension a command's source runs in: an /execute context's, a
// command block's, a player's own, else the overworld (the console). Runs: anywhere.
func SourceDimension(src command.Source) *world.Dimension {
	switch s := src.(type) {
	case *ContextSource:
		return s.dim
	case *CommandBlockSource:
		return s.d
	case *actorSource:
		return s.t.Dimension()
	case *CommandSource:
		if s.p != nil {
			if r := s.p.State().Region; r != nil {
				return r.Dimension()
			}
			return s.p.s.overworld
		}
	}
	if h, ok := SourceHost(src); ok {
		return h.overworld
	}
	return nil
}

// SourceRegion is the region a command's source runs it on: a player's own, a command
// block's, an /execute context's origin's; nil for the console, which runs outside every
// region. A command may read and change only that region's blocks and entities at once.
func SourceRegion(src command.Source) *world.Region {
	switch s := src.(type) {
	case *CommandSource:
		if s.p != nil && s.p.entity != nil {
			return s.p.entity.Region()
		}
	case *CommandBlockSource:
		return s.r
	case *actorSource:
		return s.t.e.Region()
	case *ContextSource:
		if s.runOn != nil {
			return s.runOn
		}
		return SourceRegion(s.origin)
	}
	return nil
}

// SourcePlace is where a command running for src adds an entity of dimension d: the region it runs on, which
// has one in its own chunks at once, or d for a command that runs on none of d's. Runs: the source's region.
func SourcePlace(src command.Source, d *world.Dimension) world.Place {
	if r := SourceRegion(src); r != nil && r.Dimension() == d {
		return r
	}
	return d
}

// RunOnExecutor runs fn with the context where the command may touch its executor: at once
// when there is none or it is on the region the command runs on, else on the executor's
// region at its next tick (RunOnTarget), with the context running there. It
// reports whether fn ran at once; a later run's output cannot reach the caller.
func (c *ContextSource) RunOnExecutor(fn func(c *ContextSource)) (now bool) {
	if p, ok := c.executor.(*Player); c.executor == nil || ok && p == nil || OnSource(c, c.executor) {
		fn(c)
		return true
	}
	c.runLater(fn)
	return false
}

// runLater runs fn on the region the executor is on at its next tick, with the context running
// there.
func (c *ContextSource) runLater(fn func(c *ContextSource)) {
	cp := *c
	RunOnTarget(c.executor, func(t command.Target) {
		switch t := t.(type) {
		case *Player:
			cp.runOn = t.entity.Region()
		case EntityTarget:
			cp.runOn = t.e.Region()
		}
		cp.executor = t
		// What it was positioned at belongs to the region left, unless it is the executor.
		if at, ok := cp.posEntity.(EntityTarget); ok {
			cp.posEntity = nil
			if e, ok := t.(EntityTarget); ok && e.UniqueID() == at.UniqueID() {
				cp.posEntity = t
			}
		}
		fn(&cp)
	})
}

// RunAtSource runs fn with the source where its command may run, at the next tick there: for a
// command that had to ask something of another region first. Runs: anywhere.
func RunAtSource(src command.Source, fn func(src command.Source)) {
	if p, ok := src.(*CommandSource); ok && p.p != nil {
		p.p.Run(func(*Player) { fn(src) })
		return
	}
	c := NewContextSource(src)
	if p, ok := c.executor.(*Player); c.executor != nil && (!ok || p != nil) {
		c.runLater(func(c *ContextSource) { fn(c) })
		return
	}
	d := SourceDimension(src)
	if d == nil {
		return
	}
	at := world.BlockAt(src.Position())
	d.RunAt(chunkPosOf(at[0], at[2]), func(r *world.Region) {
		cp := *c
		cp.runOn, cp.posEntity = r, nil
		fn(&cp)
	})
}

// BlockAt is the block at pos in dimension d as a command running for src sees it: its
// name and runtime ID, and false when the region the command runs on cannot answer (another
// dimension, a chunk it does not hold, or the console, which runs on none). Runs: the
// source's region.
func BlockAt(src command.Source, d *world.Dimension, pos cube.Pos) (name string, id uint32, ok bool) {
	h, hok := SourceHost(src)
	r := SourceRegion(src)
	if !hok || r == nil || r.Dimension() != d {
		return "", 0, false
	}
	id, ok = r.Block(pos, 0)
	if !ok {
		return "", 0, false
	}
	return h.reg.Blocks.Name(id), id, true
}

// LiquidAt is the block on the liquid layer at pos, as BlockAt reads the main one.
func LiquidAt(src command.Source, d *world.Dimension, pos cube.Pos) (id uint32, ok bool) {
	r := SourceRegion(src)
	if r == nil || r.Dimension() != d {
		return 0, false
	}
	return r.Block(pos, 1)
}

// TargetEyeHeight is how far a selected entity's eyes are above its feet: a player's eye
// height in its pose at the end of its last tick (State().EyeHeight), a mob's from its own
// eye point (mob.Mob.EyeHeight). Entities that are no mob answer 0, their feet.
func TargetEyeHeight(t command.Target) float32 {
	switch e := t.(type) {
	case *Player:
		return e.State().EyeHeight
	case EntityTarget:
		return e.eyeHeight()
	}
	return 0
}

// TargetMiddle is the middle of a selected player's or entity's box: a player's in its pose at the
// end of its last tick. Runs: a player anywhere, an entity on its region or from another.
func (h *Host) TargetMiddle(t command.Target) (mgl32.Vec3, bool) {
	switch e := t.(type) {
	case *Player:
		st := e.State()
		return st.Position.Add(mgl32.Vec3{0, st.height / 2, 0}), true
	case EntityTarget:
		lo, hi := e.body(h)
		return lo.Add(hi).Mul(0.5), true
	}
	return mgl32.Vec3{}, false
}

// TargetPosition is a selected entity's feet and rotation, and its dimension. Runs: a
// player anywhere, an entity on its region.
func TargetPosition(t command.Target) (feet mgl32.Vec3, rot world.Rotation, dim *world.Dimension, ok bool) {
	switch e := t.(type) {
	case *Player:
		st := e.State()
		if st.Region != nil {
			dim = st.Region.Dimension()
		}
		return st.Position, st.Rotation, dim, true
	case EntityTarget:
		return e.feet(), e.Rotation(), e.Dimension(), true
	}
	return mgl32.Vec3{}, world.Rotation{}, nil, false
}

// DimensionNamed is the open dimension BDS's command word names: overworld, nether or
// the_end; nil if it is not open.
func (h *Host) DimensionNamed(name string) *world.Dimension {
	switch name {
	case commandword.Overworld:
		return h.overworld
	case commandword.Nether:
		return h.dimension(mcdb.Nether)
	case commandword.TheEnd:
		return h.dimension(mcdb.End)
	}
	return nil
}

// actorSource is an entity running commands of its own: an NPC those of its dialogue, a command block
// minecart its command.
type actorSource struct {
	h *Host
	// t is the entity.
	t EntityTarget
	// name is the name it runs as.
	name string
	// level is the level it runs commands at.
	level command.Permission
}

// Name is the name the entity runs as.
func (s *actorSource) Name() string { return s.name }

// Permission is the level the entity runs commands at.
func (s *actorSource) Permission() command.Permission { return s.level }

// Position is the entity's own position: a minecart's is above its wheels, as measured on BDS 1.26.70.
func (s *actorSource) Position() mgl32.Vec3 { return s.t.position() }

// Rotation is where the entity looks.
func (s *actorSource) Rotation() (yaw, pitch float32) {
	rot := s.t.Rotation()
	return rot.Yaw, rot.Pitch
}

// Targets resolves a selector around the entity: @s is the entity.
func (s *actorSource) Targets(sel command.Selector) []command.Target {
	return NewContextSource(s).Targets(sel)
}
