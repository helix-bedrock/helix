package player

import (
	"encoding/binary"
	"math"
	"math/rand/v2"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The sculk charge spreader a sculk catalyst runs, as BDS 1.26.70 builds it for a catalyst in
// play (the world-generation spreader in the worldgen library is the same machine with other
// numbers): up to 32 charge cursors of at most 1000 charge each, moving over sculk and veins
// every 2 ticks, spreading veins, turning blocks under veins into sculk and growing sensors and
// shriekers on sculk.
const (
	// sculkMaxCursors is the most cursors one spreader holds.
	sculkMaxCursors = 32
	// sculkMaxCharge is the most charge one cursor holds.
	sculkMaxCharge = 1000
	// sculkGrowthCost is the charge a growth (sensor or shrieker) costs.
	sculkGrowthCost = 10
	// sculkNoGrowthRadius is the distance from the catalyst, in blocks, inside which nothing
	// grows and charge decays by 1.
	sculkNoGrowthRadius = 4
	// sculkDecayRate is the 1 in N roll a cursor on sculk uses its charge on; a vein that turns
	// nothing halves its charge on the same roll.
	sculkDecayRate = 10
	// sculkAdditionalDecay is the 1 in N roll a cursor on sculk loses charge on when it grows
	// nothing.
	sculkAdditionalDecay = 5
	// sculkShriekerOdds is the 1 in N roll a growth is a shrieker rather than a sensor.
	sculkShriekerOdds = 11
	// sculkGrowthLimit is how many sensors and shriekers near a cursor stop growth.
	sculkGrowthLimit = 3
	// sculkDecayFar is the square of (24 - the no-growth radius): the distance penalty's scale.
	sculkDecayFar = 400
)

// Cursor faces: a vein's direction bits, or one of these.
const (
	// cursorFacesNone is a new cursor's: it spreads veins in its own block only.
	cursorFacesNone int32 = -1
	// cursorFacesSculk is a cursor's on sculk: it spreads veins everywhere.
	cursorFacesSculk int32 = -2
)

// veinFaceBits is each face's bit in multi_face_direction_bits, by cube.Face (down, up,
// north, south, west, east).
var veinFaceBits = [6]uint8{1, 2, 16, 4, 8, 32}

// veinFaceOrder is the face order BDS walks to spread from every face or remove faces.
var veinFaceOrder = [6]cube.Face{cube.FaceUp, cube.FaceDown, cube.FaceNorth, cube.FaceSouth, cube.FaceWest, cube.FaceEast}

// sculkNeighbours are the 18 neighbours a cursor may move to (no corners), in BDS's order
// before shuffling.
var sculkNeighbours = [18]cube.Pos{
	{-1, -1, 0}, {0, -1, -1}, {0, -1, 0}, {0, -1, 1}, {1, -1, 0}, {-1, 0, -1}, {-1, 0, 0}, {-1, 0, 1}, {0, 0, -1},
	{0, 0, 1}, {1, 0, -1}, {1, 0, 0}, {1, 0, 1}, {-1, 1, 0}, {0, 1, -1}, {0, 1, 0}, {0, 1, 1}, {1, 1, 0},
}

// sculkReplaceable are the blocks a catalyst's vein turns into sculk, as BDS's in-play set: each
// block's default state only (so basalt and deepslate only standing upright), a fixed list that
// differs from the world-generation one.
var sculkReplaceable = [...]string{
	"stone", "granite", "diorite", "andesite", "tuff", "deepslate", "grass_block", "podzol", "dirt", "coarse_dirt",
	"mycelium", "dirt_with_roots", "moss_block", "hardened_clay", "white_terracotta",
	"orange_terracotta", "magenta_terracotta", "light_blue_terracotta", "yellow_terracotta", "lime_terracotta",
	"pink_terracotta", "gray_terracotta", "light_gray_terracotta", "cyan_terracotta", "purple_terracotta",
	"blue_terracotta", "brown_terracotta", "green_terracotta", "red_terracotta", "black_terracotta",
	"crimson_nylium", "warped_nylium", "netherrack", "basalt", "blackstone", "sand", "red_sand", "gravel",
	"soul_sand", "soul_soil", "calcite", "smooth_basalt", "clay", "dripstone_block", "end_stone", "sandstone",
	"red_sandstone", "mud", "muddy_mangrove_roots",
}

// sculkBlocks are the block states the spreader places and tests, made once with the Host.
type sculkBlocks struct {
	// sculk, catalyst, sensor and movingBlock are those blocks' default states; shrieker is a
	// shrieker with can_summon off, as a catalyst grows it; air and water are air and a water
	// source.
	sculk, catalyst, sensor, shrieker, movingBlock, air, water uint32
	// veins is the sculk vein state for each set of face bits; veinBits the bits of each vein
	// state.
	veins    [64]uint32
	veinBits map[uint32]uint8
	// replace is the set of exact block states a vein turns into sculk (sculkReplaceable's
	// default states).
	replace map[uint32]struct{}
}

// newSculkBlocks looks the spreader's states up; nil when the registry has no sculk vein.
func newSculkBlocks(blocks *registry.Blocks) *sculkBlocks {
	if blocks == nil {
		return nil
	}
	vein, ok := blocks.Block(blockname.SculkVein)
	if !ok {
		return nil
	}
	sb := &sculkBlocks{air: blocks.Air(), veinBits: make(map[uint32]uint8, 64), replace: make(map[uint32]struct{}, len(sculkReplaceable))}
	sb.sculk, _ = blocks.Block(blockname.Sculk)
	sb.catalyst, _ = blocks.Block(blockname.SculkCatalyst)
	sb.sensor, _ = blocks.Block(blockname.SculkSensor)
	sb.movingBlock, _ = blocks.Block(blockname.MovingBlock)
	sb.water, _ = blocks.Block(blockname.Water)
	sb.shrieker, _ = blocks.StateID(blockname.SculkShrieker, map[string]any{statename.Active: uint8(0), statename.CanSummon: uint8(0)})
	for bits := range int32(64) {
		id, ok := blocks.StateID(blockname.SculkVein, map[string]any{statename.MultiFaceDirectionBits: bits})
		if !ok {
			id = vein
		}
		sb.veins[bits] = id
		sb.veinBits[id] = uint8(bits) //nolint:gosec // 0 to 63
	}
	for _, n := range sculkReplaceable {
		if id, ok := blocks.Block("minecraft:" + n); ok {
			sb.replace[id] = struct{}{}
		}
	}
	return sb
}

// sculkKind is the behaviour a cursor's block has.
type sculkKind uint8

// The behaviours: any other block, a sculk vein, sculk.
const (
	sculkDefault sculkKind = iota
	sculkKindVein
	sculkKindSculk
)

// kind is the behaviour of block b.
func (sb *sculkBlocks) kind(b uint32) sculkKind {
	if b == sb.sculk {
		return sculkKindSculk
	}
	if _, ok := sb.veinBits[b]; ok {
		return sculkKindVein
	}
	return sculkDefault
}

// isVein reports a sculk vein state.
func (sb *sculkBlocks) isVein(b uint32) bool {
	_, ok := sb.veinBits[b]
	return ok
}

// hasFace reports a vein state with a face on f; false for any other block.
func (sb *sculkBlocks) hasFace(b uint32, f cube.Face) bool {
	bits, ok := sb.veinBits[b]
	return ok && bits&veinFaceBits[f] != 0
}

// sculkLevel is the world as the spreader sees it: the region in play, a fake in tests.
type sculkLevel interface {
	// block is the layer 0 block at pos; false where the chunk is not loaded here.
	block(pos cube.Pos) (uint32, bool)
	// ticking reports whether the chunk of pos ticks: a cursor in one that does not waits.
	ticking(pos cube.Pos) bool
	// set puts b at pos (a vein keeps the water it went into, air left by a vein becomes that
	// water); neighbours also updates the blocks around it.
	set(pos cube.Pos, b uint32, neighbours bool)
	// sturdy reports face f of block b holds what clings to it.
	sturdy(b uint32, f cube.Face) bool
	// regrowable reports a block a vein may grow into: a water source, or a block that can be
	// built over that is not lava or fire.
	regrowable(b uint32) bool
	// replaceable reports a block a vein turns into sculk.
	replaceable(b uint32) bool
	// growth reports a sculk sensor or shrieker in any state; calibrated sensors do not count.
	growth(b uint32) bool
	// sound plays the named sound of block b at pos.
	sound(pos cube.Pos, name string, b uint32)
	// cursorEvent sends the cursor's client event: packet.LevelEventSculkCharge for a live
	// cursor (its block, charge and faces), packet.LevelEventSculkChargePop for one that died
	// (its block only).
	cursorEvent(id int32, c sculkCursor)
}

// sculkCursor is one charge cursor.
type sculkCursor struct {
	// pos is the block it is on.
	pos cube.Pos
	// charge is what it has left, 1 to 1000 while alive.
	charge int32
	// update is the ticks it waits before it acts again (1 after a move: every 2 ticks).
	update int32
	// decay is its decay delay: 1 on sculk or veins, counting down to 0 on other blocks. It is
	// saved and kept the lowest on a merge; a cursor on any other block (air where the mob died)
	// keeps its charge and stays put however low it gets, as BDS.
	decay int32
	// faces is the vein face bits it last stood on, or cursorFacesNone or cursorFacesSculk.
	faces int32
}

// sculkSpreader is a catalyst's charge spreader: its live cursors.
type sculkSpreader struct {
	// cursors are the live cursors in order; next is the buffer the next tick's go into.
	cursors, next []sculkCursor
}

// addCursors splits charge at pos into cursors of at most 1000 until it is used up or 32
// cursors exist, as BDS: a new cursor waits 0 ticks, has decay delay 1 and no faces.
func (sp *sculkSpreader) addCursors(pos cube.Pos, charge int32) {
	for charge > 0 && len(sp.cursors) < sculkMaxCursors {
		c := min(charge, sculkMaxCharge)
		sp.cursors = append(sp.cursors, sculkCursor{pos: pos, charge: c, decay: 1, faces: cursorFacesNone})
		charge -= c
	}
}

// keep puts a cursor still alive into the next tick's list, merging it into one already on
// the same block, as BDS: charges add up to at most 1000, the lower decay delay stays.
func (sp *sculkSpreader) keep(c sculkCursor) {
	for i := range sp.next {
		n := &sp.next[i]
		if n.pos == c.pos {
			n.charge = min(n.charge+c.charge, sculkMaxCharge)
			n.decay = min(n.decay, c.decay)
			return
		}
	}
	sp.next = append(sp.next, c)
}

// update is one tick of the spreader around the catalyst at origin, as BDS's: each cursor
// acts (or waits), dies or moves; cursors meeting on a block merge; each one that died sends
// the pop event and then each merged live cursor the charge event.
func (sp *sculkSpreader) update(l sculkLevel, sb *sculkBlocks, origin cube.Pos, rnd *rand.Rand) {
	if len(sp.cursors) == 0 {
		return
	}
	sp.next = sp.next[:0]
	for _, c := range sp.cursors {
		if c.charge <= 0 {
			continue
		}
		b, ok := l.block(c.pos)
		ok = ok && l.ticking(c.pos)
		if !ok || c.update > 0 {
			// A cursor whose chunk is not ticking here waits, its delay too, as on BDS (a
			// loaded chunk beside the simulation distance does not count).
			if ok {
				c.update--
			}
			sp.keep(c)
			continue
		}
		if sp.step(l, sb, &c, b, origin, rnd) {
			sp.keep(c)
			continue
		}
		l.cursorEvent(packet.LevelEventSculkChargePop, c)
	}
	sp.cursors, sp.next = sp.next, sp.cursors
	for _, c := range sp.cursors {
		l.cursorEvent(packet.LevelEventSculkCharge, c)
	}
}

// step is one cursor acting on block b: it spreads veins, uses charge, then moves to a
// neighbour. False when it died.
func (sp *sculkSpreader) step(l sculkLevel, sb *sculkBlocks, c *sculkCursor, b uint32, origin cube.Pos, rnd *rand.Rand) bool {
	kind := sb.kind(b)
	if sb.spreadVeins(l, kind, b, c.pos, c.faces) {
		if kind != sculkKindSculk {
			b, _ = l.block(c.pos)
			kind = sb.kind(b)
		}
		l.sound(c.pos, packet.SoundEventSculkSpread, b)
	}
	c.charge = sb.useCharge(l, kind, c, origin, rnd)
	if c.charge <= 0 {
		if kind == sculkKindVein {
			sb.veinDischarged(l, c.pos)
		}
		return false
	}
	if next, ok := sb.move(l, c.pos, rnd); ok {
		if kind == sculkKindVein {
			sb.veinDischarged(l, c.pos)
		}
		c.pos = next
		b, _ = l.block(next)
	}
	switch sb.kind(b) {
	case sculkKindSculk:
		c.faces, kind = cursorFacesSculk, sculkKindSculk
	case sculkKindVein:
		c.faces, kind = int32(sb.veinBits[b]), sculkKindVein
	}
	c.update = 1
	if kind == sculkDefault {
		c.decay = max(c.decay, 1) - 1
	} else {
		c.decay = 1
	}
	return true
}

// move finds where a cursor at pos moves next among the shuffled reachable sculk and vein
// neighbours: the first vein resting on a replaceable block, else the last of them.
func (sb *sculkBlocks) move(l sculkLevel, pos cube.Pos, rnd *rand.Rand) (cube.Pos, bool) {
	var order [18]uint8
	for i := range order {
		order[i] = uint8(i) //nolint:gosec // 0 to 17
	}
	for i := uint32(1); i < 18; i++ {
		if j := rnd.Uint32() % (i + 1); j != i {
			order[i], order[j] = order[j], order[i]
		}
	}
	var to cube.Pos
	found := false
	for _, i := range order {
		d := sculkNeighbours[i]
		n := pos.Add(d)
		b, ok := l.block(n)
		if !ok {
			continue
		}
		kind := sb.kind(b)
		if kind == sculkDefault {
			continue
		}
		if abs(d[0])+abs(d[1])+abs(d[2]) == 2 && !sb.unobstructed(l, pos, d) {
			continue
		}
		to, found = n, true
		if kind == sculkKindVein && sb.veinOnReplaceable(l, b, n) {
			break
		}
	}
	return to, found
}

// unobstructed is the diagonal move test: of the two blocks the move passes beside, one must
// not be sturdy toward it.
func (sb *sculkBlocks) unobstructed(l sculkLevel, pos, d cube.Pos) bool {
	var a, b cube.Face
	switch {
	case d[0] == 0:
		a, b = signFace(d[1], cube.FaceDown, cube.FaceUp), signFace(d[2], cube.FaceNorth, cube.FaceSouth)
	case d[1] == 0:
		a, b = signFace(d[0], cube.FaceWest, cube.FaceEast), signFace(d[2], cube.FaceNorth, cube.FaceSouth)
	default:
		a, b = signFace(d[0], cube.FaceWest, cube.FaceEast), signFace(d[1], cube.FaceDown, cube.FaceUp)
	}
	for _, f := range [2]cube.Face{a, b} {
		nb, _ := l.block(pos.Side(f))
		if !l.sturdy(nb, f.Opposite()) {
			return true
		}
	}
	return false
}

// signFace is pos for a positive step, neg otherwise.
func signFace(v int, neg, pos cube.Face) cube.Face {
	if v > 0 {
		return pos
	}
	return neg
}

// veinOnReplaceable reports a vein with a face on a block the spreader may turn into sculk.
func (sb *sculkBlocks) veinOnReplaceable(l sculkLevel, b uint32, pos cube.Pos) bool {
	for _, f := range veinFaceOrder {
		if !sb.hasFace(b, f) {
			continue
		}
		if nb, ok := l.block(pos.Side(f)); ok && l.replaceable(nb) {
			return true
		}
	}
	return false
}

// spreadVeins spreads veins from the cursor's block, by its behaviour: sculk and veins
// (or a cursor that stood on sculk) spread from every face; a new cursor spreads only into
// its own block; one that stood on a vein regrows that vein where it can. True when
// something was placed.
func (sb *sculkBlocks) spreadVeins(l sculkLevel, kind sculkKind, b uint32, pos cube.Pos, faces int32) bool {
	if kind != sculkDefault || faces == cursorFacesSculk {
		return sb.spreadAll(l, b, pos, false)
	}
	if faces == cursorFacesNone {
		return sb.spreadAll(l, b, pos, true)
	}
	if !l.regrowable(b) {
		return false
	}
	l.set(pos, sb.veins[faces&63], false)
	return true
}

// spreadAll spreads veins from every face of state at pos toward every direction, only into
// pos itself when samePosOnly; true when anything was placed.
func (sb *sculkBlocks) spreadAll(l sculkLevel, state uint32, pos cube.Pos, samePosOnly bool) bool {
	n := 0
	for _, f := range veinFaceOrder {
		for _, d := range veinFaceOrder {
			if p, face, ok := sb.spreadTarget(l, state, pos, f, d, samePosOnly); ok && sb.spreadTo(l, p, face) {
				n++
			}
		}
	}
	return n > 0
}

// spreadTarget is where a vein spreads from face f of state toward direction d: the same
// block, the block beside on the same plane, or around the corner, the first that takes it.
func (sb *sculkBlocks) spreadTarget(l sculkLevel, state uint32, pos cube.Pos, f, d cube.Face, samePosOnly bool) (cube.Pos, cube.Face, bool) {
	other := !sb.isVein(state)
	if !other && !sb.hasFace(state, f) || d == f || d == f.Opposite() {
		return cube.Pos{}, 0, false
	}
	if !other && sb.hasFace(state, d) {
		return cube.Pos{}, 0, false
	}
	beside := pos.Side(d)
	cands := [3]struct {
		pos  cube.Pos
		face cube.Face
	}{{pos, d}, {beside, f}, {beside.Side(f), d.Opposite()}}
	n := 3
	if samePosOnly {
		n = 1
	}
	for _, c := range cands[:n] {
		if !sb.canSpreadInto(l, c.pos, c.face) {
			continue
		}
		cur, _ := l.block(c.pos)
		if sb.placement(l, cur, c.pos, c.face) != cur {
			return c.pos, c.face, true
		}
	}
	return cube.Pos{}, 0, false
}

// canSpreadInto is the vein spread config's test of a target: not against sculk, a
// catalyst or a moving block, and into a block a vein may take.
func (sb *sculkBlocks) canSpreadInto(l sculkLevel, pos cube.Pos, face cube.Face) bool {
	b, ok := l.block(pos)
	if !ok {
		return false
	}
	if nb, _ := l.block(pos.Side(face)); nb == sb.catalyst || nb == sb.movingBlock || nb == sb.sculk {
		return false
	}
	return l.regrowable(b) || sb.isVein(b) || b == sb.air || b == sb.water
}

// placement is cur with a vein face on face when the block on that side holds it, else cur.
func (sb *sculkBlocks) placement(l sculkLevel, cur uint32, pos cube.Pos, face cube.Face) uint32 {
	bits, isVein := sb.veinBits[cur]
	if isVein && bits&veinFaceBits[face] != 0 {
		return cur
	}
	if !isVein {
		bits = 0
	}
	nb, ok := l.block(pos.Side(face))
	if !ok || !l.sturdy(nb, face.Opposite()) {
		return cur
	}
	return sb.veins[bits|veinFaceBits[face]]
}

// spreadTo places the vein face at pos.
func (sb *sculkBlocks) spreadTo(l sculkLevel, pos cube.Pos, face cube.Face) bool {
	cur, _ := l.block(pos)
	ns := sb.placement(l, cur, pos, face)
	if ns == cur {
		return false
	}
	l.set(pos, ns, false)
	return true
}

// veinDischarged is a vein's end: faces resting on sculk are removed, and a vein left with
// none goes.
func (sb *sculkBlocks) veinDischarged(l sculkLevel, pos cube.Pos) {
	for _, f := range veinFaceOrder {
		cur, ok := l.block(pos)
		if !ok || !sb.hasFace(cur, f) {
			continue
		}
		if nb, _ := l.block(pos.Side(f)); nb == sb.sculk {
			if bits := sb.veinBits[cur] &^ veinFaceBits[f]; bits != 0 {
				l.set(pos, sb.veins[bits], true)
			} else {
				l.set(pos, sb.air, true)
			}
		}
	}
}

// useCharge is the cursor's block behaviour's charge use: sculk grows or decays, a vein
// turns blocks into sculk, any other block (air too) keeps the charge, as BDS.
func (sb *sculkBlocks) useCharge(l sculkLevel, kind sculkKind, c *sculkCursor, origin cube.Pos, rnd *rand.Rand) int32 {
	switch kind {
	case sculkKindSculk:
		return sb.sculkUseCharge(l, c, origin, rnd)
	case sculkKindVein:
		return sb.veinUseCharge(l, c, rnd)
	}
	return c.charge
}

// sculkUseCharge is sculk's charge use, on a 1 in 10 roll: outside the no-growth radius with
// air or water above and fewer than 3 growths near, it may grow a sensor or (1 in 11) a
// shrieker that cannot summon on top, paying the growth cost whether it grew or not;
// otherwise 1 in 5 the charge decays, by 1 near the catalyst and more the farther it is.
func (sb *sculkBlocks) sculkUseCharge(l sculkLevel, c *sculkCursor, origin cube.Pos, rnd *rand.Rand) int32 {
	charge := c.charge
	if rnd.IntN(sculkDecayRate) != 0 {
		return charge
	}
	dx, dy, dz := float32(origin[0]-c.pos[0]), float32(origin[1]-c.pos[1]), float32(origin[2]-c.pos[2])
	dist := dz*dz + dx*dx + dy*dy
	near := float32(sculkNoGrowthRadius*sculkNoGrowthRadius) > dist
	above := c.pos.Side(cube.FaceUp)
	if !near {
		if ab, ok := l.block(above); ok && (ab == sb.air || ab == sb.water) && sb.growthsNear(l, c.pos) < sculkGrowthLimit {
			if rnd.IntN(sculkGrowthCost) < int(charge) {
				g, sound := sb.sensor, packet.SoundEventSculkSensorPlace
				if rnd.IntN(sculkShriekerOdds) == 0 {
					g, sound = sb.shrieker, packet.SoundEventSculkShriekerPlace
				}
				l.set(above, g, true)
				l.sound(c.pos, sound, g)
			}
			return max(charge-sculkGrowthCost, 0)
		}
	}
	if rnd.IntN(sculkAdditionalDecay) != 0 {
		return charge
	}
	if near {
		return charge - 1
	}
	t := float32(math.Sqrt(float64(dist))) - sculkNoGrowthRadius
	q := min(t*t/sculkDecayFar, 1)
	return charge - max(1, int32(float32(charge)*q*0.5))
}

// growthsNear counts sculk sensors and shriekers from (x-4, y, z-4) to (x+4, y+2, z+4).
func (sb *sculkBlocks) growthsNear(l sculkLevel, pos cube.Pos) int {
	n := 0
	for x := pos[0] - 4; x <= pos[0]+4; x++ {
		for y := pos[1]; y <= pos[1]+2; y++ {
			for z := pos[2] - 4; z <= pos[2]+4; z++ {
				if b, ok := l.block(cube.Pos{x, y, z}); ok && l.growth(b) {
					n++
				}
			}
		}
	}
	return n
}

// veinUseCharge is a vein's charge use: the first of its faces (in random order) resting on a
// replaceable block turns that block into sculk, cleans up the veins around it and spreads
// veins from it, for 1 charge; with none, 1 in 10 the charge halves.
func (sb *sculkBlocks) veinUseCharge(l sculkLevel, c *sculkCursor, rnd *rand.Rand) int32 {
	cur, _ := l.block(c.pos)
	for _, f := range shuffledFaces(rnd) {
		if !sb.hasFace(cur, f) {
			continue
		}
		n := c.pos.Side(f)
		if nb, ok := l.block(n); !ok || !l.replaceable(nb) {
			continue
		}
		l.set(n, sb.sculk, true)
		l.sound(n, packet.SoundEventSculkSpread, sb.sculk)
		opp := f.Opposite()
		for _, g := range veinFaceOrder {
			if g != opp {
				sb.veinDischarged(l, n.Side(g))
			}
		}
		sb.spreadAll(l, sb.sculk, n, false)
		return c.charge - 1
	}
	if rnd.IntN(sculkDecayRate) == 0 {
		return c.charge / 2
	}
	return c.charge
}

// shuffledFaces is the six faces in BDS's random order.
func shuffledFaces(rnd *rand.Rand) [6]cube.Face {
	a := [6]cube.Face{1, 0, 2, 3, 4, 5}
	if rnd.Uint32()&1 == 0 {
		a[0], a[1] = 0, 1
	}
	for i := uint32(2); i < 6; i++ {
		var j uint32
		if i == 3 {
			j = rnd.Uint32() & 3
		} else {
			j = rnd.Uint32() % (i + 1)
		}
		if j != i {
			a[i] = a[j]
			a[j] = cube.Face(i)
		}
	}
	return a
}

// sculkRegion is the region in play as the spreader's level.
type sculkRegion struct {
	s *Host
	r *world.Region
}

// block is the layer 0 block at pos.
func (l *sculkRegion) block(pos cube.Pos) (uint32, bool) { return l.r.Block(pos, 0) }

// ticking is sculkLevel's: whether the chunk of pos ticked this tick or the last.
func (l *sculkRegion) ticking(pos cube.Pos) bool {
	recent, _ := l.r.ChunkTicked(mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}) //nolint:gosec // block X and Z fit int32 chunks
	return recent
}

// set puts b at pos as sculkLevel says.
func (l *sculkRegion) set(pos cube.Pos, b uint32, neighbours bool) {
	sb := l.s.sculk
	cur, _ := l.r.Block(pos, 0)
	switch {
	case cur == sb.water && b != sb.air && b != sb.water:
		l.r.SetBlock(pos, 1, sb.water)
	case b == sb.air:
		if w, ok := l.r.Block(pos, 1); ok && w == sb.water {
			l.r.SetBlock(pos, 1, sb.air)
			b = sb.water
		}
	}
	if l.r.SetBlock(pos, 0, b) && neighbours {
		l.r.UpdateNeighbours(pos)
	}
}

// sturdy reports face f of b holds what clings to it.
func (l *sculkRegion) sturdy(b uint32, f cube.Face) bool {
	return l.s.attach != nil && b != l.s.sculk.air && l.s.attach.Supports(b, f)
}

// regrowable is sculkLevel's.
func (l *sculkRegion) regrowable(b uint32) bool {
	blocks := l.s.reg.Blocks
	switch blocks.Properties(b).Material {
	case registry.MaterialWater:
		return b == l.s.sculk.water
	case registry.MaterialLava:
		return false
	}
	name := blocks.Name(b)
	if name == blockname.Fire || name == blockname.SoulFire {
		return false
	}
	return l.s.game != nil && l.s.game.replaceables[name]
}

// replaceable is sculkLevel's.
func (l *sculkRegion) replaceable(b uint32) bool {
	_, ok := l.s.sculk.replace[b]
	return ok
}

// growth is sculkLevel's.
func (l *sculkRegion) growth(b uint32) bool {
	name := l.s.reg.Blocks.Name(b)
	return name == blockname.SculkSensor || name == blockname.SculkShrieker
}

// sound is sculkLevel's.
func (l *sculkRegion) sound(pos cube.Pos, name string, b uint32) {
	playSound(l.r, pos, l.s.blockSound(name, blockCenter(pos), b), nil)
}

// cursorEvent is sculkLevel's: a LevelEventGeneric to the players who have the cursor's chunk.
func (l *sculkRegion) cursorEvent(id int32, c sculkCursor) {
	l.r.Broadcast(c.pos, &packet.LevelEventGeneric{EventID: id, SerialisedEventData: cursorEventData(id, c)}, nil)
}

// cursorEventData is a cursor event's compound tag as BDS sends it (network NBT, the compound's
// entries without its wrapper or end tag): x, y and z as ints, and for the charge event the
// charge and the faces ("facing") as shorts. Written by hand into one exact buffer so a tick of
// cursors does not build maps or run the NBT encoder.
func cursorEventData(id int32, c sculkCursor) []byte {
	b := make([]byte, 0, 48)
	b = appendNBTInt(b, "x", int32(c.pos[0])) //nolint:gosec // block coordinates fit int32
	b = appendNBTInt(b, "y", int32(c.pos[1])) //nolint:gosec // block coordinates fit int32
	b = appendNBTInt(b, "z", int32(c.pos[2])) //nolint:gosec // block coordinates fit int32
	if id == packet.LevelEventSculkCharge {
		b = appendNBTShort(b, cursorChargeTag, int16(c.charge)) //nolint:gosec // charge is at most 1000
		b = appendNBTShort(b, cursorFacingTag, int16(c.faces))  //nolint:gosec // faces are -2 to 63
	}
	return b
}

// NBT tag types used by the cursor events.
const (
	// nbtTagShort is a 16-bit integer tag.
	nbtTagShort = 2
	// nbtTagInt is a 32-bit integer tag.
	nbtTagInt = 3
)

// appendNBTName appends a network NBT entry's type and name (varint length, then the bytes).
func appendNBTName(b []byte, tag byte, name string) []byte {
	b = append(b, tag)
	b = binary.AppendUvarint(b, uint64(len(name)))
	return append(b, name...)
}

// appendNBTInt appends a network NBT int entry: the value as a zigzag varint.
func appendNBTInt(b []byte, name string, v int32) []byte {
	return binary.AppendVarint(appendNBTName(b, nbtTagInt, name), int64(v))
}

// appendNBTShort appends a network NBT short entry: the value little endian.
func appendNBTShort(b []byte, name string, v int16) []byte {
	return binary.LittleEndian.AppendUint16(appendNBTName(b, nbtTagShort, name), uint16(v)) //nolint:gosec // two's complement bits
}
