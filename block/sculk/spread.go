package sculk

import (
	"math"
	"math/rand/v2"

	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The sculk charge spreader a sculk catalyst runs, as BDS 1.26.70 builds it for a catalyst in
// play (the world-generation spreader in the worldgen library is the same machine with other
// numbers): up to 32 charge cursors of at most 1000 charge each, moving over sculk and veins
// every 2 ticks, spreading veins, turning blocks under veins into sculk and growing sensors and
// shriekers on sculk.
const (
	// MaxCursors is the most cursors one spreader holds.
	MaxCursors = 32
	// MaxCharge is the most charge one cursor holds.
	MaxCharge = 1000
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
	// FacesNone is a new cursor's: it spreads veins in its own block only.
	FacesNone int32 = -1
	// cursorFacesSculk is a cursor's on sculk: it spreads veins everywhere.
	cursorFacesSculk int32 = -2
)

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
	blockname.Stone, blockname.Granite, blockname.Diorite, blockname.Andesite, blockname.Tuff, blockname.Deepslate, blockname.GrassBlock, blockname.Podzol, blockname.Dirt, blockname.CoarseDirt,
	blockname.Mycelium, blockname.DirtWithRoots, blockname.MossBlock, blockname.HardenedClay, blockname.WhiteTerracotta,
	blockname.OrangeTerracotta, blockname.MagentaTerracotta, blockname.LightBlueTerracotta, blockname.YellowTerracotta, blockname.LimeTerracotta,
	blockname.PinkTerracotta, blockname.GrayTerracotta, blockname.LightGrayTerracotta, blockname.CyanTerracotta, blockname.PurpleTerracotta,
	blockname.BlueTerracotta, blockname.BrownTerracotta, blockname.GreenTerracotta, blockname.RedTerracotta, blockname.BlackTerracotta,
	blockname.CrimsonNylium, blockname.WarpedNylium, blockname.Netherrack, blockname.Basalt, blockname.Blackstone, blockname.Sand, blockname.RedSand, blockname.Gravel,
	blockname.SoulSand, blockname.SoulSoil, blockname.Calcite, blockname.SmoothBasalt, blockname.Clay, blockname.DripstoneBlock, blockname.EndStone, blockname.Sandstone,
	blockname.RedSandstone, blockname.Mud, blockname.MuddyMangroveRoots,
}

// Blocks are the block states the spreader places and tests, made once with the Host.
type Blocks struct {
	// Sculk, catalyst, sensor and MovingBlock are those blocks' default states; shrieker is a
	// shrieker with can_summon off, as a catalyst grows it; air and water are air and a water
	// source.
	Sculk, Catalyst, Sensor, Shrieker, MovingBlock, AirState, WaterState uint32
	// Veins is the sculk vein state for each set of face bits; VeinBits the bits of each vein
	// state.
	Veins [direction.MultiFaceBits + 1]uint32
	// VeinBits are the face bits of each vein state, joined from [direction.MultiFaceBit].
	VeinBits map[uint32]int32
	// replace is the set of exact block states a vein turns into sculk (sculkReplaceable's
	// default states).
	replace map[uint32]struct{}
}

// NewBlocks looks the spreader's states up; nil when the registry has no sculk vein.
func NewBlocks(blocks *registry.Blocks) *Blocks {
	if blocks == nil {
		return nil
	}
	vein, ok := blocks.Block(blockname.SculkVein)
	if !ok {
		return nil
	}
	sb := &Blocks{AirState: blocks.Air(), VeinBits: make(map[uint32]int32, direction.MultiFaceBits+1), replace: make(map[uint32]struct{}, len(sculkReplaceable))}
	sb.Sculk, _ = blocks.Block(blockname.Sculk)
	sb.Catalyst, _ = blocks.Block(blockname.SculkCatalyst)
	sb.Sensor, _ = blocks.Block(blockname.SculkSensor)
	sb.MovingBlock, _ = blocks.Block(blockname.MovingBlock)
	sb.WaterState, _ = blocks.Block(blockname.Water)
	sb.Shrieker, _ = blocks.StateID(blockname.SculkShrieker, map[string]any{statename.Active: uint8(0), statename.CanSummon: uint8(0)})
	for bits := range int32(direction.MultiFaceBits + 1) {
		id, ok := blocks.StateID(blockname.SculkVein, map[string]any{statename.MultiFaceDirectionBits: bits})
		if !ok {
			id = vein
		}
		sb.Veins[bits] = id
		sb.VeinBits[id] = bits
	}
	for _, n := range sculkReplaceable {
		if id, ok := blocks.Block(n); ok {
			sb.replace[id] = struct{}{}
		}
	}
	return sb
}

// Kind is the behaviour a cursor's block has.
type Kind uint8

// The behaviours: any other block, a sculk vein, sculk.
const (
	// KindOther is any block but a sculk vein or sculk.
	KindOther Kind = iota
	// KindVein is a sculk vein.
	KindVein
	// KindSculk is sculk itself.
	KindSculk
)

// Kind is the behaviour of block b.
func (sb *Blocks) Kind(b uint32) Kind {
	if b == sb.Sculk {
		return KindSculk
	}
	if _, ok := sb.VeinBits[b]; ok {
		return KindVein
	}
	return KindOther
}

// IsVein reports a sculk vein state.
func (sb *Blocks) IsVein(b uint32) bool {
	_, ok := sb.VeinBits[b]
	return ok
}

// hasFace reports a vein state with a face on f; false for any other block.
func (sb *Blocks) hasFace(b uint32, f cube.Face) bool {
	bits, ok := sb.VeinBits[b]
	return ok && bits&direction.MultiFaceBit(f) != 0
}

// Level is the world as the spreader sees it: the region in play, a fake in tests.
type Level interface {
	// Block is the layer 0 block at pos; false where the chunk is not loaded here.
	Block(pos cube.Pos) (uint32, bool)
	// Ticking reports whether the chunk of pos ticks: a cursor in one that does not waits.
	Ticking(pos cube.Pos) bool
	// Set puts b at pos (a vein keeps the water it went into, air left by a vein becomes that
	// water); neighbours also updates the blocks around it.
	Set(pos cube.Pos, b uint32, neighbours bool)
	// Sturdy reports face f of block b holds what clings to it.
	Sturdy(b uint32, f cube.Face) bool
	// Regrowable reports a block a vein may grow into: a water source, or a block that can be
	// built over that is not lava or fire.
	Regrowable(b uint32) bool
	// Replaceable reports a block a vein turns into sculk.
	Replaceable(b uint32) bool
	// Growth reports a sculk sensor or shrieker in any state; calibrated sensors do not count.
	Growth(b uint32) bool
	// Sound plays the named sound of block b at pos.
	Sound(pos cube.Pos, name string, b uint32)
	// CursorEvent sends the cursor's client event: packet.LevelEventSculkCharge for a live
	// cursor (its block, charge and faces), packet.LevelEventSculkChargePop for one that died
	// (its block only).
	CursorEvent(id int32, c Cursor)
}

// Cursor is one charge cursor.
type Cursor struct {
	// Pos is the block it is on.
	Pos cube.Pos
	// Charge is what it has left, 1 to 1000 while alive.
	Charge int32
	// Update is the ticks it waits before it acts again (1 after a move: every 2 ticks).
	Update int32
	// Decay is its decay delay: 1 on sculk or veins, counting down to 0 on other blocks. It is
	// saved and kept the lowest on a merge; a cursor on any other block (air where the mob died)
	// keeps its charge and stays put however low it gets, as BDS.
	Decay int32
	// Faces is the vein face bits it last stood on, or FacesNone or cursorFacesSculk.
	Faces int32
}

// Spreader is a catalyst's charge spreader: its live cursors.
type Spreader struct {
	// Cursors are the live cursors in order.
	Cursors []Cursor
	// Next is the buffer the next tick's go into.
	Next []Cursor
}

// AddCursors splits charge at pos into cursors of at most 1000 until it is used up or 32
// cursors exist, as BDS: a new cursor waits 0 ticks, has decay delay 1 and no faces.
func (sp *Spreader) AddCursors(pos cube.Pos, charge int32) {
	for charge > 0 && len(sp.Cursors) < MaxCursors {
		c := min(charge, MaxCharge)
		sp.Cursors = append(sp.Cursors, Cursor{Pos: pos, Charge: c, Decay: 1, Faces: FacesNone})
		charge -= c
	}
}

// Keep puts a cursor still alive into the next tick's list, merging it into one already on
// the same block, as BDS: charges add up to at most 1000, the lower decay delay stays.
func (sp *Spreader) Keep(c Cursor) {
	for i := range sp.Next {
		n := &sp.Next[i]
		if n.Pos == c.Pos {
			n.Charge = min(n.Charge+c.Charge, MaxCharge)
			n.Decay = min(n.Decay, c.Decay)
			return
		}
	}
	sp.Next = append(sp.Next, c)
}

// Update is one tick of the spreader around the catalyst at origin, as BDS's: each cursor
// acts (or waits), dies or moves; cursors meeting on a block merge; each one that died sends
// the pop event and then each merged live cursor the charge event.
func (sp *Spreader) Update(l Level, sb *Blocks, origin cube.Pos, rnd *rand.Rand) {
	if len(sp.Cursors) == 0 {
		return
	}
	sp.Next = sp.Next[:0]
	for _, c := range sp.Cursors {
		if c.Charge <= 0 {
			continue
		}
		b, ok := l.Block(c.Pos)
		ok = ok && l.Ticking(c.Pos)
		if !ok || c.Update > 0 {
			// A cursor whose chunk is not ticking here waits, its delay too, as on BDS (a
			// loaded chunk beside the simulation distance does not count).
			if ok {
				c.Update--
			}
			sp.Keep(c)
			continue
		}
		if sp.step(l, sb, &c, b, origin, rnd) {
			sp.Keep(c)
			continue
		}
		l.CursorEvent(packet.LevelEventSculkChargePop, c)
	}
	sp.Cursors, sp.Next = sp.Next, sp.Cursors
	for _, c := range sp.Cursors {
		l.CursorEvent(packet.LevelEventSculkCharge, c)
	}
}

// step is one cursor acting on block b: it spreads veins, uses charge, then moves to a
// neighbour. False when it died.
func (sp *Spreader) step(l Level, sb *Blocks, c *Cursor, b uint32, origin cube.Pos, rnd *rand.Rand) bool {
	kind := sb.Kind(b)
	if sb.spreadVeins(l, kind, b, c.Pos, c.Faces) {
		if kind != KindSculk {
			b, _ = l.Block(c.Pos)
			kind = sb.Kind(b)
		}
		l.Sound(c.Pos, packet.SoundEventSculkSpread, b)
	}
	c.Charge = sb.useCharge(l, kind, c, origin, rnd)
	if c.Charge <= 0 {
		if kind == KindVein {
			sb.veinDischarged(l, c.Pos)
		}
		return false
	}
	if next, ok := sb.move(l, c.Pos, rnd); ok {
		if kind == KindVein {
			sb.veinDischarged(l, c.Pos)
		}
		c.Pos = next
		b, _ = l.Block(next)
	}
	switch sb.Kind(b) {
	case KindSculk:
		c.Faces, kind = cursorFacesSculk, KindSculk
	case KindVein:
		c.Faces, kind = sb.VeinBits[b], KindVein
	}
	c.Update = 1
	if kind == KindOther {
		c.Decay = max(c.Decay, 1) - 1
	} else {
		c.Decay = 1
	}
	return true
}

// move finds where a cursor at pos moves next among the shuffled reachable sculk and vein
// neighbours: the first vein resting on a replaceable block, else the last of them.
func (sb *Blocks) move(l Level, pos cube.Pos, rnd *rand.Rand) (cube.Pos, bool) {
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
		b, ok := l.Block(n)
		if !ok {
			continue
		}
		kind := sb.Kind(b)
		if kind == KindOther {
			continue
		}
		if absInt(d[0])+absInt(d[1])+absInt(d[2]) == 2 && !sb.unobstructed(l, pos, d) {
			continue
		}
		to, found = n, true
		if kind == KindVein && sb.veinOnReplaceable(l, b, n) {
			break
		}
	}
	return to, found
}

// unobstructed is the diagonal move test: of the two blocks the move passes beside, one must
// not be sturdy toward it.
func (sb *Blocks) unobstructed(l Level, pos, d cube.Pos) bool {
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
		nb, _ := l.Block(pos.Side(f))
		if !l.Sturdy(nb, f.Opposite()) {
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
func (sb *Blocks) veinOnReplaceable(l Level, b uint32, pos cube.Pos) bool {
	for _, f := range veinFaceOrder {
		if !sb.hasFace(b, f) {
			continue
		}
		if nb, ok := l.Block(pos.Side(f)); ok && l.Replaceable(nb) {
			return true
		}
	}
	return false
}

// spreadVeins spreads veins from the cursor's block, by its behaviour: sculk and veins
// (or a cursor that stood on sculk) spread from every face; a new cursor spreads only into
// its own block; one that stood on a vein regrows that vein where it can. True when
// something was placed.
func (sb *Blocks) spreadVeins(l Level, kind Kind, b uint32, pos cube.Pos, faces int32) bool {
	if kind != KindOther || faces == cursorFacesSculk {
		return sb.spreadAll(l, b, pos, false)
	}
	if faces == FacesNone {
		return sb.spreadAll(l, b, pos, true)
	}
	if !l.Regrowable(b) {
		return false
	}
	l.Set(pos, sb.Veins[faces&direction.MultiFaceBits], false)
	return true
}

// spreadAll spreads veins from every face of state at pos toward every direction, only into
// pos itself when samePosOnly; true when anything was placed.
func (sb *Blocks) spreadAll(l Level, state uint32, pos cube.Pos, samePosOnly bool) bool {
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
func (sb *Blocks) spreadTarget(l Level, state uint32, pos cube.Pos, f, d cube.Face, samePosOnly bool) (cube.Pos, cube.Face, bool) {
	other := !sb.IsVein(state)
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
		cur, _ := l.Block(c.pos)
		if sb.placement(l, cur, c.pos, c.face) != cur {
			return c.pos, c.face, true
		}
	}
	return cube.Pos{}, 0, false
}

// canSpreadInto is the vein spread config's test of a target: not against sculk, a
// catalyst or a moving block, and into a block a vein may take.
func (sb *Blocks) canSpreadInto(l Level, pos cube.Pos, face cube.Face) bool {
	b, ok := l.Block(pos)
	if !ok {
		return false
	}
	if nb, _ := l.Block(pos.Side(face)); nb == sb.Catalyst || nb == sb.MovingBlock || nb == sb.Sculk {
		return false
	}
	return l.Regrowable(b) || sb.IsVein(b) || b == sb.AirState || b == sb.WaterState
}

// placement is cur with a vein face on face when the block on that side holds it, else cur.
func (sb *Blocks) placement(l Level, cur uint32, pos cube.Pos, face cube.Face) uint32 {
	bits, isVein := sb.VeinBits[cur]
	if isVein && bits&direction.MultiFaceBit(face) != 0 {
		return cur
	}
	if !isVein {
		bits = 0
	}
	nb, ok := l.Block(pos.Side(face))
	if !ok || !l.Sturdy(nb, face.Opposite()) {
		return cur
	}
	return sb.Veins[bits|direction.MultiFaceBit(face)]
}

// spreadTo places the vein face at pos.
func (sb *Blocks) spreadTo(l Level, pos cube.Pos, face cube.Face) bool {
	cur, _ := l.Block(pos)
	ns := sb.placement(l, cur, pos, face)
	if ns == cur {
		return false
	}
	l.Set(pos, ns, false)
	return true
}

// veinDischarged is a vein's end: faces resting on sculk are removed, and a vein left with
// none goes.
func (sb *Blocks) veinDischarged(l Level, pos cube.Pos) {
	for _, f := range veinFaceOrder {
		cur, ok := l.Block(pos)
		if !ok || !sb.hasFace(cur, f) {
			continue
		}
		if nb, _ := l.Block(pos.Side(f)); nb == sb.Sculk {
			if bits := sb.VeinBits[cur] &^ direction.MultiFaceBit(f); bits != 0 {
				l.Set(pos, sb.Veins[bits], true)
			} else {
				l.Set(pos, sb.AirState, true)
			}
		}
	}
}

// useCharge is the cursor's block behaviour's charge use: sculk grows or decays, a vein
// turns blocks into sculk, any other block (air too) keeps the charge, as BDS.
func (sb *Blocks) useCharge(l Level, kind Kind, c *Cursor, origin cube.Pos, rnd *rand.Rand) int32 {
	switch kind {
	case KindSculk:
		return sb.SculkUseCharge(l, c, origin, rnd)
	case KindVein:
		return sb.veinUseCharge(l, c, rnd)
	}
	return c.Charge
}

// SculkUseCharge is sculk's charge use, on a 1 in 10 roll: outside the no-growth radius with
// air or water above and fewer than 3 growths near, it may grow a sensor or (1 in 11) a
// shrieker that cannot summon on top, paying the growth cost whether it grew or not;
// otherwise 1 in 5 the charge decays, by 1 near the catalyst and more the farther it is.
func (sb *Blocks) SculkUseCharge(l Level, c *Cursor, origin cube.Pos, rnd *rand.Rand) int32 {
	charge := c.Charge
	if rnd.IntN(sculkDecayRate) != 0 {
		return charge
	}
	dx, dy, dz := float32(origin[0]-c.Pos[0]), float32(origin[1]-c.Pos[1]), float32(origin[2]-c.Pos[2])
	dist := dz*dz + dx*dx + dy*dy
	near := float32(sculkNoGrowthRadius*sculkNoGrowthRadius) > dist
	above := c.Pos.Side(cube.FaceUp)
	if !near {
		if ab, ok := l.Block(above); ok && (ab == sb.AirState || ab == sb.WaterState) && sb.growthsNear(l, c.Pos) < sculkGrowthLimit {
			if rnd.IntN(sculkGrowthCost) < int(charge) {
				g, sound := sb.Sensor, packet.SoundEventSculkSensorPlace
				if rnd.IntN(sculkShriekerOdds) == 0 {
					g, sound = sb.Shrieker, packet.SoundEventSculkShriekerPlace
				}
				l.Set(above, g, true)
				l.Sound(c.Pos, sound, g)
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
func (sb *Blocks) growthsNear(l Level, pos cube.Pos) int {
	n := 0
	for x := pos[0] - 4; x <= pos[0]+4; x++ {
		for y := pos[1]; y <= pos[1]+2; y++ {
			for z := pos[2] - 4; z <= pos[2]+4; z++ {
				if b, ok := l.Block(cube.Pos{x, y, z}); ok && l.Growth(b) {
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
func (sb *Blocks) veinUseCharge(l Level, c *Cursor, rnd *rand.Rand) int32 {
	cur, _ := l.Block(c.Pos)
	for _, f := range shuffledFaces(rnd) {
		if !sb.hasFace(cur, f) {
			continue
		}
		n := c.Pos.Side(f)
		if nb, ok := l.Block(n); !ok || !l.Replaceable(nb) {
			continue
		}
		l.Set(n, sb.Sculk, true)
		l.Sound(n, packet.SoundEventSculkSpread, sb.Sculk)
		opp := f.Opposite()
		for _, g := range veinFaceOrder {
			if g != opp {
				sb.veinDischarged(l, n.Side(g))
			}
		}
		sb.spreadAll(l, sb.Sculk, n, false)
		return c.Charge - 1
	}
	if rnd.IntN(sculkDecayRate) == 0 {
		return c.Charge / 2
	}
	return c.Charge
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

// Air is the air state.
func (sb *Blocks) Air() uint32 { return sb.AirState }

// Water is a water source's state.
func (sb *Blocks) Water() uint32 { return sb.WaterState }

// Replaces reports a block state a vein turns into sculk.
func (sb *Blocks) Replaces(b uint32) bool {
	_, ok := sb.replace[b]
	return ok
}

// absInt is |v|.
func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// The warden spawn tracker's numbers.
const (
	// MaxThreatLevel is the highest warning level, at which a warden comes.
	MaxThreatLevel      = 4
	threatCooldownTicks = 200
	threatDecreaseTicks = 12000
	wardenThreatTag     = "WardenThreatLevel"
	wardenCooldownTag   = "WardenThreatLevelIncreaseCooldown"
	wardenDecreaseTag   = "WardenThreatDecreaseTimer"
)

// WardenTracker is how often shriekers warned a player: the warning level, the
// cooldown before it may rise again, and the timer that brings it down.
type WardenTracker struct {
	// Level is the warning level, Cooldown the ticks before it may rise again.
	Level, Cooldown int32
	timer           int32
}

// Raise puts the level up, called only when the cooldown is over.
func (w *WardenTracker) Raise() {
	w.Level = min(max(w.Level, -1)+1, MaxThreatLevel)
	w.Cooldown, w.timer = threatCooldownTicks, threatDecreaseTicks
}

// Tick counts the cooldown down and lowers the level when its timer runs out.
func (w *WardenTracker) Tick() {
	if w.Level > 0 {
		if w.timer > 0 {
			w.timer--
		}
		if w.timer <= 0 {
			w.Level = min(max(w.Level-1, 0), MaxThreatLevel)
			w.timer = threatDecreaseTicks
		}
	}
	if w.Cooldown > 0 {
		w.Cooldown--
	}
}

// Load takes the tracker from a player's save.
func (w *WardenTracker) Load(saved map[string]any) {
	w.Level, _ = saved[wardenThreatTag].(int32)
	w.Cooldown, _ = saved[wardenCooldownTag].(int32)
	w.timer, _ = saved[wardenDecreaseTag].(int32)
}

// Save writes the tracker to a player's save.
func (w *WardenTracker) Save(saved map[string]any) {
	saved[wardenThreatTag] = w.Level
	saved[wardenCooldownTag] = w.Cooldown
	saved[wardenDecreaseTag] = w.timer
}

// wardenReplies are the warden's reply sounds by warning level.
var wardenReplies = [...]string{
	packet.SoundEventWardenNearbyClose, packet.SoundEventWardenNearbyCloser,
	packet.SoundEventWardenNearbyClosest, packet.SoundEventListeningAngry,
}

// WardenReply is the warden's reply sound at a warning level, empty for none.
func WardenReply(level int32) string {
	if level <= 0 || int(level) > len(wardenReplies) {
		return ""
	}
	return wardenReplies[level-1]
}
