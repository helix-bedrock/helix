package circuit

import (
	"maps"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// Piston rules from BDS 1.26.60.
const (
	// pistonCarryHeight is how far above a moving block an entity still rides on it.
	pistonCarryHeight = 0.05
	// pistonChainDepth is how many blocks on an arm's push is passed along.
	pistonChainDepth = 12
	// pistonAtRest is the arm's last progress up to which a piston counts as not out (holds).
	pistonAtRest = 0.0001
	// nameSlime is the block that throws what it pushes.
	nameSlime = "minecraft:slime"
)

// A piston's states as BDS saves them.
const (
	pistonRetracted uint8 = iota
	pistonExpanding
	pistonExpanded
	pistonRetracting
)

// Saved fields of a piston and of a block on the move.
const (
	tagProgress     = "Progress"
	tagLastProgress = "LastProgress"
	tagState        = "State"
	tagNewState     = "NewState"
	tagSticky       = "Sticky"
	tagAttached     = "AttachedBlocks"
	tagBreaks       = "BreakBlocks"
)

// pistonFaces is the way each facing_direction state of a piston points: BDS's
// table has the sides the other way round from other blocks.
var pistonFaces = [6]cube.Face{cube.FaceDown, cube.FaceUp, cube.FaceSouth, cube.FaceNorth, cube.FaceEast, cube.FaceWest}

// pistonHorizontal is the first of the four sideways facings in pistonFaces.
const pistonHorizontal = 2

// pistonFacing is one of those states, which is how BDS walks the blocks.
type pistonFacing uint8

// opposite is the state pointing the other way.
func (f pistonFacing) opposite() pistonFacing { return f ^ 1 }

// neighbourOrder is the order BDS looks at a sticky block's neighbours: all but the
// one given.
var neighbourOrder = [6][5]pistonFacing{
	{1, 2, 3, 4, 5},
	{0, 2, 3, 4, 5},
	{1, 0, 3, 4, 5},
	{1, 0, 2, 4, 5},
	{1, 0, 2, 3, 5},
	{1, 0, 2, 3, 4},
}

// loadPistonRules reads BDS's rules.
func loadPistonRules() (pistonRules, error) {
	d, err := data.PistonMoveData()
	if err != nil {
		return pistonRules{}, err
	}
	return pistonRules{immovable: nameSet(d.Immovable), breaks: nameSet(d.Breaks), noPull: nameSet(d.NoPull), sticky: nameSet(d.Sticky)}, nil
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// facingOf is the way a piston or arm block points.
func (t *Ticker) facingOf(block uint32) pistonFacing {
	f := intState(t.blocks.States(block), statename.FacingDirection)
	if f < 0 || f >= int32(len(pistonFaces)) {
		return 0
	}
	return pistonFacing(f) //nolint:gosec // checked above
}

// pistonBlockedFace is the way signal travels when it comes in at a piston's front,
// which is what the piston does not take.
func pistonBlockedFace(block uint32, t *Ticker) redstone.Face {
	return redstone.Face(pistonFaces[t.facingOf(block).opposite()]) //nolint:gosec // faces fit
}

// pistonRules is what pistons do with each block name.
type pistonRules struct {
	immovable, breaks, noPull, sticky map[string]bool
}

// pistonEntity is a piston's block entity, which moves the blocks and is what the
// client draws the arm from. Runs: owner of its chunk.
type pistonEntity struct {
	t                *Ticker
	saved            map[string]any
	sticky           bool
	progress, last   float32
	state, newState  uint8
	lastState        uint8
	attached, breaks []cube.Pos
	// pushed is if this sticky piston was last moved by a plain one that faces it, pulled if a
	// piston this plain one pushed has pulled it back. Neither is saved, as BDS.
	pushed, pulled bool
	// cut is if the last look at what moves came to a chunk that is not loaded.
	cut bool
}

// SaveData is the piston as BDS saves it.
func (e *pistonEntity) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(e.saved)
	if m == nil {
		m = map[string]any{}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityPistonArm
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[nbtkey.IsMovable] = flag(e.state == pistonRetracted)
	m[tagProgress], m[tagLastProgress] = e.progress, e.last
	m[tagState], m[tagNewState] = e.state, e.newState
	m[tagSticky] = flag(e.sticky)
	m[tagAttached], m[tagBreaks] = posList(e.attached), posList(e.breaks)
	return m
}

// NetworkData is what the client needs to draw the arm and what it carries: all of it.
func (e *pistonEntity) NetworkData(pos cube.Pos) map[string]any { return e.SaveData(pos) }

// posList is positions as BDS saves them: three numbers each, in one list.
func posList(l []cube.Pos) []any {
	out := make([]any, 0, 3*len(l))
	for _, p := range l {
		out = append(out, int32(p[0]), int32(p[1]), int32(p[2])) //nolint:gosec // block coordinates fit int32
	}
	return out
}

// listPos is posList turned around.
func listPos(v any) []cube.Pos {
	l := nbtnum.Ints(v)
	out := make([]cube.Pos, 0, len(l)/3)
	for i := 0; i+2 < len(l); i += 3 {
		out = append(out, cube.Pos{int(l[i]), int(l[i+1]), int(l[i+2])})
	}
	return out
}

// loadPiston brings back a saved piston.
func (t *Ticker) loadPiston(saved map[string]any) *pistonEntity {
	e := &pistonEntity{t: t, saved: maps.Clone(saved)}
	e.progress, _ = saved[tagProgress].(float32)
	e.last, _ = saved[tagLastProgress].(float32)
	e.state, _ = saved[tagState].(uint8)
	e.newState, _ = saved[tagNewState].(uint8)
	e.lastState = e.state
	sticky, _ := saved[tagSticky].(uint8)
	e.sticky = sticky != 0
	e.attached, e.breaks = listPos(saved[tagAttached]), listPos(saved[tagBreaks])
	return e
}

// TickBlockEntity is BDS's piston tick: the power read, the start or end
// of a move, then the arm's step. BDS reads the power and starts or ends a move only
// on the tick after the circuits evaluate, when its counter has reached the interval;
// the arm steps every tick. So a block a piston sets down is always in place for the
// next evaluation, and signal can go through it before a sticky piston pulls it back.
func (e *pistonEntity) TickBlockEntity(r *world.Region, pos cube.Pos) {
	t := e.t
	block, ok := r.Block(pos, 0)
	if !ok || t.kind(block) != kindPiston {
		return
	}
	// One that can no longer stand does not move: it waits for its removal.
	if !e.holds(r, pos, block) {
		r.ScheduleTick(pos, block, 1, 0)
		return
	}
	dir := t.facingOf(block)
	e.last = e.progress
	sys := t.circuitOf(r).sys
	strength := sys.Strength(toPos(pos))
	if e.newState == pistonExpanding && e.state != pistonExpanding && strength == 0 {
		e.newState = e.state
	}
	// As BDS, while it stays extended it keeps projectiles in its arm's block on the ground.
	if e.state == pistonExpanded && e.lastState == pistonExpanded {
		e.groundProjectiles(r, pos, dir, true)
	}
	if e.lastState != e.state {
		e.moveSound(r, pos)
		e.lastState = e.state
	}
	if !sys.SignalTick() {
		e.readPower(strength)
		e.settle()
		if e.newState != e.state {
			// BDS sends the piston only when its state changes, before the arm steps;
			// the client moves the arm on its own from there. Sent on every tick, the
			// client's arm and its collision are reset to a step behind. change sends it.
			if !e.change(r, pos, block, dir) {
				return
			}
			// BDS pushes once as a move starts, before the arm steps, then again after
			// the step: a block's first push sees it still where it stood. The arm only
			// pushes after a step: as an extend starts it has not left the base, so it
			// leaves what is in the base's block (helix-bedrock/helix#70).
			if e.state == pistonExpanding || e.state == pistonRetracting {
				e.pushEntities(r, pos, dir, false)
			}
		}
	}
	e.step()
	if e.state == pistonExpanding || e.state == pistonRetracting {
		e.pushEntities(r, pos, dir, true)
	}
}

// groundProjectiles sets the projectiles touching the arm's block on or off the ground: the
// whole block at the piston plus its facing times the progress, as BDS. Runs: owner of the
// piston's region.
func (e *pistonEntity) groundProjectiles(r *world.Region, pos cube.Pos, dir pistonFacing, on bool) {
	ground := e.t.ground.get()
	if ground == nil {
		return
	}
	front := pos.Side(pistonFaces[dir])
	lo := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
	lo = lo.Add(mgl32.Vec3{float32(front[0] - pos[0]), float32(front[1] - pos[1]), float32(front[2] - pos[2])}.Mul(e.progress))
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	c := e.t.circuitOf(r)
	c.found = r.AppendEntitiesIn(c.found[:0], lo[0]-plateReach, lo[2]-plateReach, hi[0]+plateReach, hi[2]+plateReach)
	for _, o := range c.found {
		ground(r, o, lo, hi, on)
	}
}

// readPower asks for a move when the power is on or off. Without a component (-1)
// BDS leaves the piston as it is.
func (e *pistonEntity) readPower(strength int16) {
	switch {
	case strength < 0:
	case strength > 0 && e.state == pistonRetracted && e.newState == pistonRetracted:
		e.newState = pistonExpanding
	case strength == 0 && e.state == pistonExpanded && e.newState == pistonExpanded:
		e.newState = pistonRetracting
	}
}

// settle asks for the end of a move whose arm has gone all the way.
func (e *pistonEntity) settle() {
	switch {
	case e.state == pistonRetracting && e.progress <= 0:
		e.progress, e.newState = 0, pistonRetracted
	case e.state == pistonExpanding && e.progress >= 1:
		e.progress, e.newState = 1, pistonExpanded
	}
}

// step moves the arm on, every tick.
func (e *pistonEntity) step() {
	step := e.t.settings.Get().Piston.Step
	switch e.state {
	case pistonExpanding:
		e.progress = min(e.progress+step, 1)
	case pistonRetracting:
		e.progress = max(e.progress-step, 0)
	}
}

// pushEntities moves what a moving block runs into out in front of it, what rides on a
// block moving sideways, and with arm what the arm runs into. Runs: owner of its chunk.
func (e *pistonEntity) pushEntities(r *world.Region, pos cube.Pos, dir pistonFacing, arm bool) {
	expanding := e.state == pistonExpanding
	if e.pistonBox() == nil || (!expanding && e.state != pistonRetracting) {
		return
	}
	front := pos.Side(pistonFaces[dir])
	step := mgl32.Vec3{float32(front[0] - pos[0]), float32(front[1] - pos[1]), float32(front[2] - pos[2])}
	travel, gone, moved := step, e.progress, e.progress-e.last
	if !expanding {
		travel, gone, moved = step.Mul(-1), 1-e.progress, e.last-e.progress
	}
	c := e.t.circuitOf(r)
	// While entities move, BDS puts the arm back where it was at the start of the tick, so
	// what is pushed runs into the arm as it was, not into where it has just stepped to.
	progress := e.progress
	e.progress = e.last
	for _, at := range e.attached {
		e.blockPush(c, at, travel, gone, moved)
	}
	// The arm pushes outwards after the blocks, also while a sticky one draws back, as BDS.
	if arm && (expanding || e.sticky) {
		at := mgl32.Vec3{float32(pos[0]), float32(pos[1]), float32(pos[2])}
		e.armPush(c, at.Add(step.Mul(progress)), at.Add(step.Mul(e.last)), step, nil, 0)
	}
	e.progress = progress
}

// pistonBox is how the piston sees entities: the engine's own answer for pistons, else
// what plates see.
func (e *pistonEntity) pistonBox() EntityBoxFunc {
	if box := e.t.pistonBox.get(); box != nil {
		return box
	}
	return e.t.entityBox.get()
}

// pushOut is how far the entity box eLo..eHi goes along travel to be out of lo..hi, false
// if it is not in it.
func pushOut(lo, hi, eLo, eHi, travel mgl32.Vec3) (by mgl32.Vec3, ok bool) {
	if eHi[0] <= lo[0] || eLo[0] >= hi[0] || eHi[1] <= lo[1] || eLo[1] >= hi[1] || eHi[2] <= lo[2] || eLo[2] >= hi[2] {
		return by, false
	}
	for i := range 3 {
		switch {
		case travel[i] > 0:
			by[i] = hi[i] - eLo[i]
		case travel[i] < 0:
			by[i] = lo[i] - eHi[i]
		}
	}
	return by, true
}

// armPush moves entities out of the arm, a whole block with its low corner at lo. What the
// engine says goes on pushing (a falling block) pushes what is in the next block too, not
// itself again, up to pistonChainDepth blocks on, as BDS. was is the arm's low corner at the
// start of the tick: an entity still inside that box (a push cut short by a cobweb or powder
// snow left it there) is pushed that much further, as BDS's move pushes it out of the arm it
// starts in on top of the push (helix-bedrock/helix#64). Only the arm itself (depth 0) has it.
func (e *pistonEntity) armPush(c *regionCircuit, lo, was, travel mgl32.Vec3, skip *world.Entity, depth int) {
	box := e.pistonBox()
	if box == nil || depth > pistonChainDepth {
		return
	}
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	c.found = c.r.AppendEntitiesIn(c.found[:0], lo[0]-plateReach, lo[2]-plateReach, hi[0]+plateReach, hi[2]+plateReach)
	var chain []*world.Entity
	for _, o := range c.found {
		if o == skip {
			continue
		}
		eLo, eHi, _, ok := box(o)
		if !ok {
			continue
		}
		by, in := pushOut(lo, hi, eLo, eHi, travel)
		if !in {
			continue
		}
		if depth == 0 {
			if out, embedded := pushOut(was, was.Add(mgl32.Vec3{1, 1, 1}), eLo, eHi, travel); embedded {
				by = by.Add(out)
			}
		}
		if e.moveEntity(c.r, o, Push{By: by, Arm: true}) {
			chain = append(chain, o)
		}
	}
	for _, o := range chain {
		e.armPush(c, lo.Add(travel), lo, travel, o, depth+1)
	}
}

// blockPush moves entities out of the block that started at base and has gone this far
// along travel, moved of it this tick. Its box is the block's own shape, so a slab pushes
// only what is in its half, and a block with no shape pushes nothing. A block also takes
// along what rides on it, and slime throws what it pushes.
func (e *pistonEntity) blockPush(c *regionCircuit, base cube.Pos, travel mgl32.Vec3, gone, moved float32) {
	box := e.pistonBox()
	if box == nil {
		return
	}
	to := base
	for i := range 3 {
		switch {
		case travel[i] > 0:
			to[i]++
		case travel[i] < 0:
			to[i]--
		}
	}
	sLo, sHi, launch := mgl32.Vec3{}, mgl32.Vec3{1, 1, 1}, false
	if be, ok := c.r.BlockEntity(to); ok {
		if m, isMoving := be.(*movingEntity); isMoving {
			launch = e.t.blocks.Name(m.block) == nameSlime
			if shape := e.t.movedShape.get(); shape != nil {
				if sLo, sHi, ok = shape(c.r, to, m.block); !ok {
					return
				}
			}
		}
	}
	// As BDS, the block's box is its shape in the whole block it was in at the start of the
	// tick and in the one it is in now, together: a block half way from x 15 to 14 tests
	// x 14 to 16, one half way from 15 to 16 still only 15 to 16.
	at := mgl32.Vec3{float32(base[0]), float32(base[1]), float32(base[2])}
	now, was := wholeBlock(at.Add(travel.Mul(gone))), wholeBlock(at.Add(travel.Mul(gone-moved)))
	var lo, hi mgl32.Vec3
	for i := range 3 {
		lo[i], hi[i] = min(now[i], was[i])+sLo[i], max(now[i], was[i])+sHi[i]
	}
	c.found = c.r.AppendEntitiesIn(c.found[:0], lo[0]-plateReach, lo[2]-plateReach, hi[0]+plateReach, hi[2]+plateReach)
	for _, o := range c.found {
		eLo, eHi, _, ok := box(o)
		if !ok {
			continue
		}
		if travel[1] == 0 && eLo[1] >= hi[1] && eLo[1] < hi[1]+pistonCarryHeight {
			// As BDS, a rider steps half a block on each of the move's three pushes, the one
			// as it starts too, while it stands over the block's whole block at the start of
			// the tick (faces count): measured, a trident stuck in the middle of the top of
			// pushed packed ice goes 1.5 blocks, one a quarter in from the side it leaves 1.
			x, z := (eLo[0]+eHi[0])/2, (eLo[2]+eHi[2])/2
			if x >= was[0]+sLo[0] && x <= was[0]+sHi[0] && z >= was[2]+sLo[2] && z <= was[2]+sHi[2] {
				e.moveEntity(c.r, o, Push{By: travel.Mul(e.t.settings.Get().Piston.Step)})
			}
			continue
		}
		if by, in := pushOut(lo, hi, eLo, eHi, travel); in {
			e.moveEntity(c.r, o, Push{By: by, Launch: launch})
		}
	}
}

// wholeBlock is the corner of the block p is in.
func wholeBlock(p mgl32.Vec3) mgl32.Vec3 {
	return mgl32.Vec3{float32(math.Floor(float64(p[0]))), float32(math.Floor(float64(p[1]))), float32(math.Floor(float64(p[2])))}
}

// moveEntity moves an entity through the engine's hook, which knows how each kind moves;
// true if what it ran into goes on pushing.
func (e *pistonEntity) moveEntity(r *world.Region, o *world.Entity, p Push) bool {
	if push := e.t.entityPush.get(); push != nil {
		return push(r, o, p)
	}
	o.Apply(world.Movement{Pos: o.Position().Add(p.By), Rot: o.Rotation(), OnGround: o.OnGround(), Tick: o.Tick()})
	return false
}

// change starts or ends a move; false if the piston cannot move now.
func (e *pistonEntity) change(r *world.Region, pos cube.Pos, block uint32, dir pistonFacing) bool {
	t := e.t
	front := pos.Side(pistonFaces[dir])
	switch e.newState {
	case pistonExpanding:
		e.state = pistonExpanding
		if !e.collect(r, pos, front, dir, dir) || !e.ask(r, pos, Extend, dir) {
			e.state = pistonRetracted
			e.attached, e.breaks = e.attached[:0], e.breaks[:0]
			return false
		}
		// The client moves the attached blocks itself when it hears of the move,
		// skipping a plain arm but not a sticky one, so it must hear before the arm
		// is set where the first block stood. BDS's block changes reach the client
		// after the piston; Helix's go at once, so the piston goes first here.
		r.SendBlockEntity(pos)
		e.spawnMoving(r, pos, dir, true)
		// BDS tells the piston's own neighbours as it starts to move, then the arm's as
		// the arm is set, and the arm takes the place of water in its block.
		r.UpdateNeighbours(pos)
		arm := t.armOf(block)
		if r.SetBlock(front, 0, arm) {
			r.UpdateNeighbours(front)
		}
		t.dropLiquid(r, front)
	case pistonRetracting:
		e.state = pistonRetracting
		// What a sticky piston pulls is found with its arm still out, which the walk passes
		// over, so the guard hears of it before anything changes.
		back := dir.opposite()
		pull := e.sticky && e.collect(r, pos, front.Side(pistonFaces[dir]), dir, back)
		if e.sticky && e.cut {
			// It waits for the rest to load, as after a start, rather than leave behind what
			// it holds: a piston of BDS never ticks before the chunks around it are loaded.
			e.stayOut()
			return false
		}
		if !pull {
			e.attached, e.breaks = e.attached[:0], e.breaks[:0]
		}
		if !e.ask(r, pos, Retract, dir) {
			e.stayOut()
			return false
		}
		r.UpdateNeighbours(pos)
		// As BDS, the arm's place is emptied whatever stands there, without drops, and a liquid
		// in the cell stays. A piston whose arm was replaced while out is already gone (holds).
		if r.SetBlock(front, 0, t.blocks.Air()) {
			r.UpdateNeighbours(front)
		}
		// As BDS, after the arm is gone, stuck projectiles in the arm's block fly for a
		// tick: one lying in a mob hits it.
		e.groundProjectiles(r, pos, dir, false)
		if pull {
			e.spawnMoving(r, pos, back, false)
		}
		r.SendBlockEntity(pos)
	case pistonExpanded, pistonRetracted:
		move := dir
		if e.newState == pistonRetracted {
			move = dir.opposite()
		}
		e.finish(r, move)
		e.state = e.newState
		r.SendBlockEntity(pos)
	}
	return true
}

// stayOut leaves a piston that was about to pull back as it is, to try again.
func (e *pistonEntity) stayOut() {
	e.state, e.newState = pistonExpanded, pistonExpanded
	e.attached, e.breaks = e.attached[:0], e.breaks[:0]
}

// ask asks the guard about the move of kind just collected, the piston pointing dir: false
// keeps the piston as it is.
func (e *pistonEntity) ask(r *world.Region, pos cube.Pos, kind ChangeKind, dir pistonFacing) bool {
	return e.t.allowed(r, &Change{Kind: kind, Pos: pos, Facing: pistonFaces[dir], Sticky: e.sticky, Moves: e.attached, Breaks: e.breaks})
}

// collect is BDS's look at what moves, from at in direction move: false if the
// piston is stopped or there are too many. The first block counts as reached the way
// the piston points, so one that is pulled was not reached along the move: a block that
// cannot move, or one that only moves when pushed straight, is then just left behind.
func (e *pistonEntity) collect(r *world.Region, pos, at cube.Pos, reached, move pistonFacing) bool {
	e.attached, e.breaks, e.cut = e.attached[:0], e.breaks[:0], false
	if !e.walk(r, pos, at, reached, move) {
		return false
	}
	return len(e.attached) <= e.t.settings.Get().Piston.PushLimit
}

// walk adds the block at at and what it takes along. reached is the way it was
// reached. A block already listed is done.
func (e *pistonEntity) walk(r *world.Region, pos, at cube.Pos, reached, move pistonFacing) bool {
	t := e.t
	if slices.Contains(e.attached, at) {
		return true
	}
	if y := r.Dimension().Range(); at[1] < y[0] || at[1] > y[1] {
		return false
	}
	block, ok := r.Block(at, 0)
	if !ok {
		e.cut = true
		r.Reach(mcdb.ChunkPos{int32(at[0] >> 4), int32(at[2] >> 4)}) //nolint:gosec // block X and Z fit int32 chunks
		return false
	}
	pulling := e.state == pistonRetracting
	// A pulling piston's own arm is still out as it looks: it is passed over like air.
	if block == t.blocks.Air() || pulling && at == pos.Side(pistonFaces[move.opposite()]) && t.IsArm(block) {
		return true
	}
	name := t.blocks.Name(block)
	rules := &t.pistons
	switch {
	case rules.breaks[name]:
		if reached == move && !slices.Contains(e.breaks, at) {
			e.breaks = append(e.breaks, at)
		}
		return true
	case rules.immovable[name]:
		// Only one in the way of the move stops it; one beside a sticky block stays.
		return reached != move
	case rules.noPull[name] && reached != move:
		// These only move when pushed straight on: nothing sticks to them.
		return true
	case t.kind(block) == kindPiston:
		// A piston that is out does not move, and one to the side is simply left. The moving
		// piston is one too: its state is already set, so slime that reaches round to it leaves
		// it standing, and a push that would carry it into itself is stopped.
		if be, ok := r.BlockEntity(at); ok {
			if o, ok := be.(*pistonEntity); ok && o.state != pistonRetracted {
				return reached != move
			}
		}
	}
	e.attached = append(e.attached, at)
	// Past the limit the push fails whatever else the walk finds, so stop here: a
	// blocked piston walks again every redstone tick, and a full walk of a big slime
	// blob or a long line is a way to lag the server. Helix's own rule; same result.
	if len(e.attached) > t.settings.Get().Piston.PushLimit {
		return false
	}
	if !rules.sticky[name] {
		return e.walk(r, pos, at.Side(pistonFaces[move]), move, move)
	}
	for _, f := range neighbourOrder[reached.opposite()] {
		n := at.Side(pistonFaces[f])
		if nb, ok := r.Block(n, 0); ok && f != move && rules.sticky[t.blocks.Name(nb)] && t.blocks.Name(nb) != name {
			// Slime does not hold on to honey.
			continue
		}
		if !e.walk(r, pos, n, f, move) {
			return false
		}
	}
	return true
}

// spawnMoving breaks what is in the way and turns what moves into moving blocks, one
// on from where they stood. Their block entities go with them. As BDS's move start
// (each block by) it takes the blocks one at a time, the one
// farthest along the move first, so each goes into a place already emptied: the
// moving block is set where it goes and the old place emptied, both telling their
// neighbours (BDS's flag 3), so observers, wire and falling blocks next to either
// place react.
func (e *pistonEntity) spawnMoving(r *world.Region, pos cube.Pos, move pistonFacing, expanding bool) {
	t := e.t
	for _, at := range e.breaks {
		if b, ok := r.Block(at, 0); ok && b != t.blocks.Air() {
			t.fall(r, at, b)
		}
	}
	sortAlong(e.attached, pos, move)
	for _, at := range e.attached {
		e.moveOne(r, pos, at, move, expanding)
	}
}

// sortAlong puts the blocks farthest along move first (BDS's sort), which is
// also the order BDS sets them down in.
func sortAlong(l []cube.Pos, pos cube.Pos, move pistonFacing) {
	step := pos.Side(pistonFaces[move])
	dx, dy, dz := step[0]-pos[0], step[1]-pos[1], step[2]-pos[2]
	slices.SortStableFunc(l, func(a, b cube.Pos) int {
		da := (a[0]-pos[0])*dx + (a[1]-pos[1])*dy + (a[2]-pos[2])*dz
		db := (b[0]-pos[0])*dx + (b[1]-pos[1])*dy + (b[2]-pos[2])*dz
		return db - da
	})
}

// moveOne turns the block at at into a moving block one on along move. A piston's arm
// is never moved (BDS skips it). As BDS, the moving block keeps the liquid layer only
// when pistons do not break that liquid, so water stays behind as nothing: the liquid
// layer is emptied before the block leaves, so no water is left where it stood.
func (e *pistonEntity) moveOne(r *world.Region, pos, at cube.Pos, move pistonFacing, expanding bool) {
	t := e.t
	air := t.blocks.Air()
	block, ok := r.Block(at, 0)
	if !ok || t.IsArm(block) {
		return
	}
	liquid, _ := r.Block(at, 1)
	if t.pistons.breaks[t.blocks.Name(liquid)] {
		liquid = air
	}
	e.markPushed(r, pos, at, block)
	r.ItemsMovedAt(at)
	carried := takeCarried(r, at)
	// As an extend starts, BDS first empties a cell that no other block of the move goes
	// into, before the moving block is set where it goes.
	if back := at.Side(pistonFaces[move.opposite()]); expanding && back != pos && !slices.Contains(e.attached, back) && r.SetBlock(at, 0, air) {
		r.UpdateNeighbours(at)
	}
	to := at.Side(pistonFaces[move])
	if r.SetBlock(to, 0, t.moving) {
		if be, ok := r.BlockEntity(to); ok {
			if m, ok := be.(*movingEntity); ok {
				m.block, m.liquid, m.carried, m.piston, m.expanding = block, liquid, carried, pos, expanding
				r.SendBlockEntity(to)
			}
		}
		r.UpdateNeighbours(to)
	}
	t.dropLiquid(r, at)
	if r.SetBlock(at, 0, air) {
		r.UpdateNeighbours(at)
	}
}

// dropLiquid empties the liquid layer at pos, telling the neighbours, as BDS does where a
// piston's arm or a moved block takes or leaves a cell.
func (t *Ticker) dropLiquid(r *world.Region, pos cube.Pos) {
	if b, ok := r.Block(pos, 1); ok && b != t.blocks.Air() && r.SetBlock(pos, 1, t.blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}

// finish sets the moved blocks down where they went, one on from the positions kept,
// and forgets them.
func (e *pistonEntity) finish(r *world.Region, move pistonFacing) {
	for _, at := range e.attached {
		to := at.Side(pistonFaces[move])
		if be, ok := r.BlockEntity(to); ok {
			if m, ok := be.(*movingEntity); ok {
				m.arrive(r, to)
			}
		}
	}
	e.attached, e.breaks = e.attached[:0], e.breaks[:0]
}

// moveSound is the piston's sound as a move starts.
func (e *pistonEntity) moveSound(r *world.Region, pos cube.Pos) {
	var sound string
	switch e.state {
	case pistonExpanding:
		sound = packet.SoundEventPistonOut
	case pistonRetracting:
		sound = packet.SoundEventPistonIn
	default:
		return
	}
	r.Broadcast(pos, &packet.LevelSoundEvent{
		SoundType: sound, Position: mgl32.Vec3{float32(pos[0]) + 0.5, float32(pos[1]) + 0.5, float32(pos[2]) + 0.5},
		ExtraData: -1,
	}, nil)
}

// armOf is the arm of a piston block, facing as it does.
func (t *Ticker) armOf(piston uint32) uint32 {
	name := blockname.PistonArmCollision
	if t.blocks.Name(piston) == blockname.StickyPiston {
		name = blockname.StickyPistonArmCollision
	}
	return t.named(name, piston)
}

// IsArm reports whether block is a piston's arm.
func (t *Ticker) IsArm(block uint32) bool {
	return int(block) < len(t.arms) && t.arms[block]
}

// ArmAlone reports whether block at pos is a piston's arm with no piston behind it. A piston in a
// chunk that is not loaded counts as there. Runs: owner of the chunk.
func (t *Ticker) ArmAlone(r *world.Region, pos cube.Pos, block uint32) bool {
	if !t.IsArm(block) {
		return false
	}
	b, ok := r.Block(pos.Side(pistonFaces[t.facingOf(block)].Opposite()), 0)
	return ok && t.kind(b) != kindPiston
}

// armNeighbour removes an arm whose piston is gone, and asks a piston that can no longer
// stand to go a tick later (holds), as BDS.
func (t *Ticker) armNeighbour(r *world.Region, pos cube.Pos, block uint32) {
	if t.IsArm(block) {
		behind := pos.Side(pistonFaces[t.facingOf(block)].Opposite())
		if b, ok := r.Block(behind, 0); ok && t.kind(b) != kindPiston && r.SetBlock(pos, 0, t.blocks.Air()) {
			r.UpdateNeighbours(pos)
		}
		return
	}
	if e, ok := t.pistonAt(r, pos); ok && !e.holds(r, pos, block) {
		r.ScheduleTick(pos, block, 1, 0)
	}
}

// pistonAt is the piston block entity at pos, if there is one.
func (t *Ticker) pistonAt(r *world.Region, pos cube.Pos) (*pistonEntity, bool) {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return nil, false
	}
	e, ok := be.(*pistonEntity)
	return e, ok
}

// holds is BDS's survival rule of a piston block: one whose arm has left its base must have its
// own arm in front, unless it is drawing back. A piston that is in, or whose move has just
// started, always stands.
func (e *pistonEntity) holds(r *world.Region, pos cube.Pos, block uint32) bool {
	if e.state == pistonRetracting || e.last <= pistonAtRest {
		return true
	}
	front, ok := r.Block(pos.Side(pistonFaces[e.t.facingOf(block)]), 0)
	return !ok || front == e.t.armOf(block)
}

// removeLoose takes away a piston that can no longer stand (holds), without drops and leaving
// what is in front, as BDS. Runs: owner of the chunk.
func (t *Ticker) removeLoose(r *world.Region, pos cube.Pos, block uint32) {
	if e, ok := t.pistonAt(r, pos); ok && !e.holds(r, pos, block) && r.SetBlock(pos, 0, t.blocks.Air()) {
		r.UpdateNeighbours(pos)
	}
}

// pistonFront is the way a piston or arm block points, as a circuit face.
func (t *Ticker) pistonFront(block uint32) redstone.Face {
	return redstone.Face(pistonFaces[t.facingOf(block)]) //nolint:gosec // faces fit
}
