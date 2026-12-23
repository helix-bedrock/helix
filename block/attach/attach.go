// Package attach is what torches, lanterns and ladders need from the blocks
// around them, as BDS 1.26.60 does it: which faces of a block hold something,
// where such a block may be placed, how it turns to what holds it, and when it
// falls off.
package attach

import (
	"math"

	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The block kinds this package places, from BDS's placement rules.
const (
	kindTorch   = "torch"
	kindLantern = "lantern"
	kindLadder  = "ladder"
)

// SnowFull is the height state of a full block of snow layers, one less than how many there are.
const SnowFull = 7

// shelfSide is the face a shelf holds things on: its back, away from its direction.
func shelfSide(state string) (cube.Face, bool) {
	c, ok := direction.Parse(state)
	return c.Opposite().Face(), ok
}

// Table holds the rules. It does not change after New, so any region may read
// it.
type Table struct {
	blocks *registry.Blocks
	kinds  map[string]string
	rules  map[string]data.SupportRule
	hang   map[string]bool
	solid  map[string]bool
	// ruled is, per block state ID known at New, whether survives has a rule for the block:
	// most blocks hang on nothing, and a neighbour change next to one skips survives' name
	// checks. A state past its end goes through them.
	ruled []bool
	// settles is, per block state ID known at New, whether the block looks for its holder as soon as
	// it is set (settlesAlone). A state past its end does not.
	settles []bool
	// rule is, per block state ID known at New, its block's support rule (rules by its name)
	// as an index into ruleNames, whose 0 is none: Supports reads no map. A state past
	// its end, or every state when the rules do not fit a byte, reads rules.
	rule      []uint8
	ruleNames []data.SupportRule
	// wire is, per block state ID known at New, what redstone wire's canSurvive reads of
	// it: wireDrowns on the liquid layer, wireRests below the wire. A state past its end
	// goes through WireFlags by name.
	wire []uint8
}

// Bits of Table.wire.
const (
	// wireDrowns marks water and flowing water: wire in such a block's liquid layer breaks.
	wireDrowns uint8 = 1 << iota
	// wireRests marks a block whose top face holds wire: a full hold.
	wireRests
)

// New loads BDS's rules.
func New(blocks *registry.Blocks) (*Table, error) {
	support, err := data.SupportData()
	if err != nil {
		return nil, err
	}
	placement, err := data.PlacementData()
	if err != nil {
		return nil, err
	}
	t := &Table{blocks: blocks, kinds: map[string]string{}, rules: support.Rules, hang: nameSet(support.HangFrom), solid: nameSet(support.Solid)}
	for name, p := range placement {
		if p.Rule == kindTorch || p.Rule == kindLantern || p.Rule == kindLadder {
			t.kinds[name] = p.Rule
		}
	}
	t.ruled = make([]bool, blocks.Count())
	t.settles = make([]bool, blocks.Count())
	t.rule = make([]uint8, blocks.Count())
	t.ruleNames = []data.SupportRule{data.SupportNone}
	index := map[data.SupportRule]uint8{data.SupportNone: 0}
	for id := range t.ruled {
		name := blocks.Name(uint32(id))            //nolint:gosec // a block state ID
		t.ruled[id] = t.hasRule(uint32(id))        //nolint:gosec // a block state ID
		t.settles[id] = t.settlesAlone(uint32(id)) //nolint:gosec // a block state ID
		rule := t.rules[name]
		i, ok := index[rule]
		if !ok {
			if len(t.ruleNames) > math.MaxUint8 {
				t.rule = nil
				continue
			}
			i = uint8(len(t.ruleNames)) //nolint:gosec // checked above
			index[rule] = i
			t.ruleNames = append(t.ruleNames, rule)
		}
		if t.rule != nil {
			t.rule[id] = i
		}
	}
	t.wire = make([]uint8, blocks.Count())
	for id := range t.wire {
		t.wire[id] = t.WireFlags(uint32(id)) //nolint:gosec // a block state ID
	}
	return t, nil
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// RuleOf is the support rule of block's name.
func (t *Table) RuleOf(block uint32) data.SupportRule {
	if int(block) < len(t.rule) {
		return t.ruleNames[t.rule[block]]
	}
	return t.rules[t.blocks.Name(block)]
}

func stateString(states map[string]any, key string) string {
	s, _ := states[key].(string)
	return s
}

// stateInt reads a number or bit state, -1 if the block has none.
func stateInt(states map[string]any, key string) int {
	switch v := states[key].(type) {
	case int32:
		return int(v)
	case uint8:
		return int(v)
	}
	return -1
}

// holdsTorch reports whether the block at pos holds a torch on face. A mob
// spawner holds one on any face.
func (t *Table) holdsTorch(r *world.Region, pos cube.Pos, face cube.Face) bool {
	b, ok := r.Block(pos, 0)
	return ok && (t.blocks.Name(b) == blockname.MobSpawner || t.Supports(b, face))
}

// isSolid is the check a ladder makes of the block it leans on.
func (t *Table) isSolid(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && t.solid[t.blocks.Name(b)]
}

// canHang reports whether a lantern at pos may hang from the block above it:
// any block whose underside holds things, the thin blocks such as fences and
// chains, and a hopper facing down.
func (t *Table) canHang(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok {
		return false
	}
	if t.Supports(b, cube.FaceDown) {
		return true
	}
	name := t.blocks.Name(b)
	return t.hang[name] || name == blockname.Hopper && stateInt(t.blocks.States(b), statename.FacingDirection) == int(cube.FaceDown)
}

// CanHang reports whether something can hang from the block above pos, as a lantern or a
// bell does.
func (t *Table) CanHang(r *world.Region, pos cube.Pos) bool { return t.canHang(r, pos) }

// onFloor reports whether the block below pos holds a lantern.
func (t *Table) onFloor(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.Supports(b, cube.FaceUp)
}

// MayPlace is BDS's mayPlace for these blocks: something around pos must hold
// the block, wherever the player clicked. True for every other block.
func (t *Table) MayPlace(r *world.Region, pos cube.Pos, block uint32, clicked cube.Face) bool {
	name := t.blocks.Name(block)
	switch name {
	case blockname.RedstoneWire:
		return t.WireSurvives(r, pos)
	case blockname.UnpoweredRepeater, blockname.PoweredRepeater, blockname.UnpoweredComparator, blockname.PoweredComparator:
		return t.DiodeSurvives(r, pos)
	}
	if PressurePlate.Of(t.blocks, block) {
		return t.DiodeSurvives(r, pos)
	}
	if IsRail(t.blocks, block) {
		b, ok := r.Block(pos.Side(cube.FaceDown), 0)
		return ok && t.Holds(b, cube.FaceUp, Full)
	}
	if Button.Of(t.blocks, block) {
		b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
		return ok && t.Holds(b, clicked, Full)
	}
	if isHangingSign(name) {
		return t.hangingSignHeld(r, pos, block)
	}
	if SignOrBanner.Of(t.blocks, block) {
		return t.bannerHeld(r, pos, block)
	}
	if isCake(name) {
		return t.solidMaterial(r, pos.Side(cube.FaceDown))
	}
	if t.isWoolCarpet(block) {
		return t.notAir(r, pos.Side(cube.FaceDown))
	}
	if name == blockname.FlowerPot {
		return t.onFloor(r, pos)
	}
	if name == blockname.Conduit {
		// Only on top of a block: one of solid material, or one that holds a block on its top.
		// A conduit never breaks when that block goes.
		return clicked == cube.FaceUp && (t.solidMaterial(r, pos.Side(cube.FaceDown)) || t.onFloor(r, pos))
	}
	if blockfamily.Candle.Has(name) {
		// CandleBlockItem's useOn: the block below must hold it on its top.
		return t.onFloor(r, pos)
	}
	if isCluster(name) {
		return t.clusterMayPlace(r, pos, clicked)
	}
	if IsFrame(name) {
		// ItemFrameBlock's mayPlace reads the face clicked, not the state: the state handed
		// in is still the item's default.
		return t.solidMaterial(r, pos.Side(clicked.Opposite()))
	}
	if name == blockname.TripwireHook {
		b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
		return ok && !direction.Vertical(clicked) && t.Holds(b, clicked, Full)
	}
	switch t.kinds[name] {
	case kindTorch:
		return t.torchMayPlace(r, pos, name)
	case kindLantern:
		return t.onFloor(r, pos) || t.canHang(r, pos)
	case kindLadder:
		if direction.Vertical(clicked) {
			return false
		}
		for _, f := range direction.Sides() {
			if t.isSolid(r, pos.Side(f.Opposite())) {
				return true
			}
		}
		return false
	}
	return true
}

// WireSurvives is BDS's canSurvive for redstone wire: no water in the block, and
// below it a top face with a full hold.
func (t *Table) WireSurvives(r *world.Region, pos cube.Pos) bool {
	if b, ok := r.Block(pos, 1); ok && t.WireOf(b)&wireDrowns != 0 {
		return false
	}
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.WireOf(b)&wireRests != 0
}

// WireOf is the wire bits of a block state: from the table, or by name past its end.
func (t *Table) WireOf(block uint32) uint8 {
	if int(block) < len(t.wire) {
		return t.wire[block]
	}
	return t.WireFlags(block)
}

// WireFlags works out the wire bits of a block state by its name and holds.
func (t *Table) WireFlags(block uint32) uint8 {
	var f uint8
	if IsWater(t.blocks, block) {
		f |= wireDrowns
	}
	if t.Holds(block, cube.FaceUp, Full) {
		f |= wireRests
	}
	return f
}

// ButtonHeld is BDS's canSurvive for buttons: the block behind gives a full hold on the face
// the button is on. What is not loaded counts as holding.
func (t *Table) ButtonHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	face := cube.Face(stateInt(t.blocks.States(block), statename.FacingDirection)) //nolint:gosec // state values are small
	b, ok := r.Block(pos.Side(face.Opposite()), 0)
	return !ok || t.Holds(b, face, Full)
}

// LeverHeld is BDS's canSurvive for levers: the block behind gives a full hold on
// the face the lever sits on, as a button's holder does. What is not loaded counts
// as holding.
func (t *Table) LeverHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	face := LeverFace(stateString(t.blocks.States(block), statename.LeverDirection))
	b, ok := r.Block(pos.Side(face.Opposite()), 0)
	return !ok || t.Holds(b, face, Full)
}

// isLever reports whether block is a lever.
func (t *Table) isLever(block uint32) bool { return t.blocks.Name(block) == blockname.Lever }

// LeverHolder is where the block holding the lever at pos is.
func (t *Table) LeverHolder(pos cube.Pos, block uint32) cube.Pos {
	return pos.Side(LeverFace(stateString(t.blocks.States(block), statename.LeverDirection)).Opposite())
}

// LeverFace is the face of its holder a lever with lever_direction state sits on: up on a
// floor, down under a ceiling, else the side it points out of.
func LeverFace(state string) cube.Face {
	switch state {
	case statename.ValueUpNorthSouth, statename.ValueUpEastWest:
		return cube.FaceUp
	case statename.ValueDownNorthSouth, statename.ValueDownEastWest:
		return cube.FaceDown
	}
	if c, ok := direction.Parse(state); ok {
		return c.Face()
	}
	return cube.FaceUp
}

// DiodeSurvives is BDS's canSurvive for repeaters, comparators and pressure plates: below
// them a top face with any hold.
func (t *Table) DiodeSurvives(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.Holds(b, cube.FaceUp, Any)
}

// Solid is the check for a solid block, as a ladder makes of what it leans on and
// a comparator of what it reads through.
func (t *Table) Solid(block uint32) bool { return t.solid[t.blocks.Name(block)] }

// torchMayPlace refuses a torch in a liquid (an underwater torch only in lava)
// and needs a holder on one of the sides or below. BDS looks at the clicked face
// only later, for which way the torch turns.
func (t *Table) torchMayPlace(r *world.Region, pos cube.Pos, name string) bool {
	if b, ok := r.Block(pos, 0); ok {
		if IsLava(t.blocks, b) || IsWater(t.blocks, b) && name != blockname.UnderwaterTorch {
			return false
		}
	}
	for _, f := range direction.Clockwise() {
		if t.holdsTorch(r, pos.Side(f.Opposite()), f) {
			return true
		}
	}
	return t.holdsTorch(r, pos.Side(cube.FaceDown), cube.FaceUp)
}

// TorchFace is the face of its holder a torch placed at pos sits on: the one
// clicked if that block holds it (never under a block), else the first side that
// does, else the floor.
func (t *Table) TorchFace(r *world.Region, pos cube.Pos, clicked cube.Face) cube.Face {
	if clicked != cube.FaceDown && t.holdsTorch(r, pos.Side(clicked.Opposite()), clicked) {
		return clicked
	}
	for _, f := range direction.Clockwise() {
		if t.holdsTorch(r, pos.Side(f.Opposite()), f) {
			return f
		}
	}
	return cube.FaceUp
}

// LanternHangs reports whether a lantern placed at pos hangs: clicked from below
// when it can hang there, or when the floor does not hold it.
func (t *Table) LanternHangs(r *world.Region, pos cube.Pos, clicked cube.Face) bool {
	return clicked == cube.FaceDown && t.canHang(r, pos) || !t.onFloor(r, pos)
}

// LadderFace is the face a ladder placed at pos faces: the one clicked if the
// block behind is solid, else the first side with a solid block behind it.
func (t *Table) LadderFace(r *world.Region, pos cube.Pos, clicked cube.Face) (cube.Face, bool) {
	if t.isSolid(r, pos.Side(clicked.Opposite())) {
		return clicked, true
	}
	for _, f := range direction.Sides() {
		if t.isSolid(r, pos.Side(f.Opposite())) {
			return f, true
		}
	}
	return 0, false
}

// TorchState is the torch_facing_direction of a torch on face of its holder. The
// state names the way the torch leans, away from the face it sits on.
func TorchState(face cube.Face) string {
	if c, ok := direction.Of(face); ok {
		return c.Opposite().String()
	}
	return statename.ValueTop
}

// commandTorchSides are the faces of a torch's holder in the order a command tries them: the
// wall to the west first, then east, north and south.
var commandTorchSides = [...]cube.Face{cube.FaceEast, cube.FaceWest, cube.FaceSouth, cube.FaceNorth}

// CommandTorch is the torch_facing_direction of a torch a command puts at pos without one: on
// the first wall that is a full block, else on the floor. Redstone and soul torches do not turn:
// they keep the state they were set with. Measured on BDS. Runs: owner of the chunk.
func (t *Table) CommandTorch(r *world.Region, pos cube.Pos, name string) (state string, turns bool) {
	switch {
	case t.kinds[name] != kindTorch, name == blockname.SoulTorch, name == blockname.RedstoneTorch, name == blockname.UnlitRedstoneTorch:
		return "", false
	}
	for _, f := range commandTorchSides {
		if t.holdsTorch(r, pos.Side(f.Opposite()), f) {
			return TorchState(f), true
		}
	}
	return TorchState(cube.FaceUp), true
}

// torchFaceOf is TorchState turned around; an unknown direction counts as the
// floor, as in BDS.
func torchFaceOf(state string) cube.Face {
	if c, ok := direction.Parse(state); ok {
		return c.Opposite().Face()
	}
	return cube.FaceUp
}

// bannerHolder is the block a banner needs solid, as BannerBlock's canSurvive: below a
// standing banner, behind a wall banner (the side away from its facing).
func (t *Table) bannerHolder(pos cube.Pos, block uint32) (cube.Pos, bool) {
	states := t.blocks.States(block)
	if _, standing := states[statename.GroundSignDirection]; standing {
		return pos.Side(cube.FaceDown), true
	}
	f := stateInt(states, statename.FacingDirection)
	if f < int(cube.FaceNorth) || f > int(cube.FaceEast) {
		return cube.Pos{}, false
	}
	return pos.Side(cube.Face(f).Opposite()), true
}

// bannerHeld reports whether a banner at pos has its holder.
func (t *Table) bannerHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	holder, ok := t.bannerHolder(pos, block)
	return ok && t.solidMaterial(r, holder)
}

// solidMaterial is BDS's Material isSolid of the block at pos, which banners stand on.
func (t *Table) solidMaterial(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && t.blocks.Properties(b).SolidMaterial
}

// hasRule reports whether Survives has a rule for block: every other block survives any
// neighbour change.
func (t *Table) hasRule(block uint32) bool {
	name := t.blocks.Name(block)
	return SignOrBanner.Of(t.blocks, block) || t.isWoolCarpet(block) || isCake(name) || name == blockname.FlowerPot ||
		IsFrame(name) || isCluster(name) || t.kinds[name] != ""
}

// settlesAlone reports whether block looks for its holder in the tick after it is set, however it
// was set (a command, a structure, a plugin), and breaks without one: every torch but the soul
// torch, banners, item frames and buttons. Rails and tripwire hooks do too, which the circuit
// sees to. Every other block stays until something changes. Measured on BDS.
func (t *Table) settlesAlone(block uint32) bool {
	name := t.blocks.Name(block)
	switch {
	case Button.Of(t.blocks, block), IsFrame(name):
		return true
	case SignOrBanner.Of(t.blocks, block):
		return !isSign(name)
	}
	return t.kinds[name] == kindTorch && name != blockname.SoulTorch
}

// Survives reports whether the block at pos still has its holder after the block
// at from changed. A holder in a chunk that is not loaded counts as there. Torches, frames and
// crystal clusters look only when from is their holder, so one set without a holder stays while
// other blocks around it change; the rest look at every change, and at one of their own place
// (from is pos), as a copied block does. Measured on BDS.
func (t *Table) Survives(r *world.Region, pos, from cube.Pos, block uint32) bool {
	if int(block) < len(t.ruled) && !t.ruled[block] {
		return true
	}
	if holder, only := t.onlyHolder(pos, block); only && from != holder {
		return true
	}
	return t.Held(r, pos, block)
}

// onlyHolder is where the holder of a torch, a frame or a crystal cluster at pos is, whose
// change is the only one the block looks at; false for every other block.
func (t *Table) onlyHolder(pos cube.Pos, block uint32) (cube.Pos, bool) {
	name := t.blocks.Name(block)
	switch {
	case IsFrame(name):
		return t.frameHolder(pos, block)
	case isCluster(name):
		face, ok := blockFace(stateString(t.blocks.States(block), statename.BlockFace))
		return pos.Side(face.Opposite()), ok
	case t.kinds[name] == kindTorch:
		face := torchFaceOf(stateString(t.blocks.States(block), statename.TorchFacingDirection))
		return pos.Side(face.Opposite()), true
	}
	return cube.Pos{}, false
}

// Held reports whether block at pos has its holder now. A block Survives has no rule for (a
// button, which the circuit asks ButtonHeld for) needs none, and a holder in a chunk that is not loaded counts as there. Runs: owner of the chunk.
func (t *Table) Held(r *world.Region, pos cube.Pos, block uint32) bool {
	name, states := t.blocks.Name(block), t.blocks.States(block)
	above, below := pos.Side(cube.FaceUp), pos.Side(cube.FaceDown)
	switch {
	case isHangingSign(name):
		return !loaded(r, above) || t.hangingSignHeld(r, pos, block)
	case SignOrBanner.Of(t.blocks, block):
		// A wall sign or wall banner that faces up or down has no holder at all.
		holder, ok := t.bannerHolder(pos, block)
		return ok && (!loaded(r, holder) || t.solidMaterial(r, holder))
	case isCake(name):
		return !loaded(r, below) || t.solidMaterial(r, below)
	case t.isWoolCarpet(block):
		return !loaded(r, below) || t.notAir(r, below)
	case name == blockname.FlowerPot:
		return !loaded(r, below) || t.onFloor(r, pos)
	case IsFrame(name):
		holder, ok := t.frameHolder(pos, block)
		return !ok || !loaded(r, holder) || t.solidMaterial(r, holder)
	case isCluster(name):
		face, known := blockFace(stateString(states, statename.BlockFace))
		b, ok := r.Block(pos.Side(face.Opposite()), 0)
		return !known || !ok || t.Supports(b, face)
	}
	switch t.kinds[name] {
	case kindTorch:
		face := torchFaceOf(stateString(states, statename.TorchFacingDirection))
		holder := pos.Side(face.Opposite())
		return !loaded(r, holder) || t.holdsTorch(r, holder, face)
	case kindLantern:
		if stateInt(states, statename.Hanging) > 0 {
			return !loaded(r, above) || t.canHang(r, pos)
		}
		return !loaded(r, below) || t.onFloor(r, pos)
	case kindLadder:
		f := stateInt(states, statename.FacingDirection)
		if f < int(cube.FaceNorth) || f > int(cube.FaceEast) {
			f = int(cube.FaceUp)
		}
		holder := pos.Side(cube.Face(f).Opposite())
		return !loaded(r, holder) || t.isSolid(r, holder)
	}
	return true
}

func loaded(r *world.Region, pos cube.Pos) bool {
	_, ok := r.Block(pos, 0)
	return ok
}

// FallFunc removes a block that lost its holder and throws out its drops.
type FallFunc func(r *world.Region, pos cube.Pos, block uint32)

// Ticker adds falling off to another BlockTicker.
type Ticker struct {
	world.BlockTicker
	table *Table
	fall  FallFunc
}

// NewTicker returns a Ticker that calls fall for a block that lost its holder and
// hands everything else to next.
func NewTicker(table *Table, fall FallFunc, next world.BlockTicker) *Ticker {
	return &Ticker{BlockTicker: next, table: table, fall: fall}
}

// NeighbourChanged breaks a block whose holder is gone: at once when another block changed, a tick
// later when from is its own place, as for one that was copied there.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 {
		survives := t.table.Survives(r, pos, from, block)
		if !survives && from != pos {
			t.fall(r, pos, block)
			return
		}
		// The circuit has a lever look when its holder changed; one that was copied looks as well.
		if !survives || from == pos && t.table.isLever(block) && !t.table.LeverHeld(r, pos, block) {
			r.ScheduleTick(pos, block, settleDelay, 0)
		}
	}
	t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
}

// settleDelay is how many ticks after it was set a block looks for its holder.
const settleDelay = 1

// Placed has a block that settles alone look for its holder a tick later, when what holds it may
// have been set as well. One that is held needs no look: its holder tells it when it goes.
func (t *Ticker) Placed(r *world.Region, pos cube.Pos, block uint32, layer uint8) {
	if !t.PassesPlaced(block, layer) {
		var held bool
		if Button.Of(t.table.blocks, block) {
			held = t.table.ButtonHeld(r, pos, block)
		} else {
			held = t.table.Held(r, pos, block)
		}
		if !held {
			r.ScheduleTick(pos, block, settleDelay, 0)
		}
	}
	t.BlockTicker.Placed(r, pos, block, layer)
}

// QueuedTick breaks a block that has no holder.
func (t *Ticker) QueuedTick(r *world.Region, pos cube.Pos, block uint32) {
	if now, ok := r.Block(pos, 0); ok && now == block && !t.table.Held(r, pos, now) {
		t.fall(r, pos, now)
		return
	}
	t.BlockTicker.QueuedTick(r, pos, block)
}

// clusters are the crystals that grow out of the face of a block: amethyst clusters and buds
// and ice crystals all share one BDS block kind.
var clusters = map[string]bool{
	blockname.AmethystCluster:   true,
	blockname.LargeAmethystBud:  true,
	blockname.MediumAmethystBud: true,
	blockname.SmallAmethystBud:  true,
	blockname.IceCrystal:        true,
}

func isCluster(name string) bool { return clusters[name] }

// blockFace reads a minecraft:block_face state: the face of the holder the block grows from.
func blockFace(state string) (cube.Face, bool) {
	for f := cube.FaceDown; f <= cube.FaceEast; f++ {
		if f.String() == state {
			return f, true
		}
	}
	return 0, false
}

// clusterMayPlace is a cluster's mayPlace: the block behind the clicked face must hold it on that
// face with a full hold (centre and edge), and the block below pos must not be a dirt path. A
// placed cluster stays on a centre hold.
func (t *Table) clusterMayPlace(r *world.Region, pos cube.Pos, clicked cube.Face) bool {
	b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
	if !ok || !t.Holds(b, clicked, Full) {
		return false
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.blocks.Name(below) != blockname.GrassPath
}

// isWoolCarpet reports whether block is a wool carpet. BDS's carpet stands on any block but air
// (water, a dirt path, leaves, a pane), for placing and staying alike. Moss and pale moss
// carpets have rules of their own.
func (t *Table) isWoolCarpet(block uint32) bool {
	name := t.blocks.Name(block)
	return Carpet.Of(t.blocks, block) && name != blockname.MossCarpet && name != blockname.PaleMossCarpet
}

// notAir reports whether the block at pos is loaded and not air.
func (t *Table) notAir(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos, 0)
	return ok && b != t.blocks.Air()
}

// isCake reports whether name is a cake or a candle cake. A cake's and a candle
// cake's canSurvive need a solid material below; both
// mayPlace and neighborChanged ask it. BDS breaks the block on a tick it schedules then
// (one tick); Helix breaks it at once.
func isCake(name string) bool {
	return name == blockname.Cake || blockfamily.CandleCake.Has(name)
}

// IsFrame reports whether name is an item frame or a glow item frame.
func IsFrame(name string) bool { return name == blockname.Frame || name == blockname.GlowFrame }

// frameHolder is the block an item frame hangs on, as ItemFrameBlock's mayPlace and
// neighbourChanged find it: the one behind it, away from where it faces. It needs solid
// material.
func (t *Table) frameHolder(pos cube.Pos, block uint32) (cube.Pos, bool) {
	f := stateInt(t.blocks.States(block), statename.FacingDirection)
	if f < int(cube.FaceDown) || f > int(cube.FaceEast) {
		return cube.Pos{}, false
	}
	return pos.Side(cube.Face(f).Opposite()), true
}

// isHangingSign reports whether name is a hanging sign. The other signs are held the way a
// banner is: by solid material below or behind.
func isHangingSign(name string) bool { return blockfamily.HangingSign.Has(name) }

// isSign reports whether name is a sign of any kind, not a banner.
func isSign(name string) bool {
	return isHangingSign(name) || blockfamily.StandingSign.Has(name) || blockfamily.WallSign.Has(name)
}

// hangingSignHeld is HangingSignBlock's canSurvive: one hanging from a side always stays,
// one under a block needs something above to hang from. BDS asks the block above for its
// support type; Helix reads that as a lantern's rule (written from BDS 1.26.60, medium).
func (t *Table) hangingSignHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	if stateInt(t.blocks.States(block), statename.Hanging) == 0 {
		return true
	}
	return t.canHang(r, pos)
}

// Next is the ticker this one hands every call it does not take to.
func (t *Ticker) Next() world.BlockTicker { return t.BlockTicker }

// PassesNeighbour reports whether block on layer has no survival rule and is no lever, so
// NeighbourChanged only hands it on.
func (t *Ticker) PassesNeighbour(block uint32, layer uint8) bool {
	return layer != 0 || int(block) < len(t.table.ruled) && !t.table.ruled[block] && !t.table.isLever(block)
}

// PassesPlaced reports whether block on layer does not settle alone, so Placed only hands it on.
func (t *Ticker) PassesPlaced(block uint32, layer uint8) bool {
	return layer != 0 || int(block) >= len(t.table.settles) || !t.table.settles[block]
}

// PassesQueued implements world.ChainLink: only blocks with a survival rule look at their holder.
func (t *Ticker) PassesQueued(block uint32) bool {
	return int(block) < len(t.table.ruled) && !t.table.ruled[block]
}
