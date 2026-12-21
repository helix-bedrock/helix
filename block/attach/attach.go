// Package attach is what torches, lanterns and ladders need from the blocks
// around them, as BDS 1.26.60 does it: which faces of a block hold something,
// where such a block may be placed, how it turns to what holds it, and when it
// falls off.
package attach

import (
	"math"
	"strings"

	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
)

// The block kinds this package places, from BDS's placement rules.
const (
	kindTorch   = "torch"
	kindLantern = "lantern"
	kindLadder  = "ladder"
)

// snowFull is the height state of a full block of snow layers.
const snowFull = 7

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
	rules  map[string]string
	hang   map[string]bool
	solid  map[string]bool
	// ruled is, per block state ID known at New, whether survives has a rule for the block:
	// most blocks hang on nothing, and a neighbour change next to one skips survives' name
	// checks. A state past its end goes through them.
	ruled []bool
	// rule is, per block state ID known at New, its block's support rule (rules by its name)
	// as an index into ruleNames, whose 0 is "" (none): Supports reads no map. A state past
	// its end, or every state when the rules do not fit a byte, reads rules.
	rule      []uint8
	ruleNames []string
}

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
	t.rule = make([]uint8, blocks.Count())
	t.ruleNames = []string{""}
	index := map[string]uint8{"": 0}
	for id := range t.ruled {
		name := blocks.Name(uint32(id)) //nolint:gosec // a block state ID
		t.ruled[id] = t.hasRule(name)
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
	return t, nil
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

// ruleOf is the support rule of block's name, "" for none.
func (t *Table) ruleOf(block uint32) string {
	if int(block) < len(t.rule) {
		return t.ruleNames[t.rule[block]]
	}
	return t.rules[t.blocks.Name(block)]
}

// Supports reports whether face of block holds what is attached to it.
func (t *Table) Supports(block uint32, face cube.Face) bool {
	states := t.blocks.States(block)
	switch t.ruleOf(block) {
	case "all":
		return true
	case "top":
		return face == cube.FaceUp
	case "bottom":
		return face == cube.FaceDown
	case "ends":
		return direction.Vertical(face)
	case "not_top":
		return face != cube.FaceUp
	case "stairs":
		return stairsHold(states, face)
	case "slab":
		top := stateString(states, statename.VerticalHalf) == "top"
		return top && face == cube.FaceUp || !top && face == cube.FaceDown
	case "trapdoor":
		return trapdoorHolds(states, face)
	case "shelf":
		side, ok := shelfSide(stateString(states, direction.CardinalState))
		return ok && side == face
	case "chain":
		return stateString(states, "pillar_axis") == "y" && direction.Vertical(face)
	case "rod":
		f := stateInt(states, "facing_direction")
		return (f == int(cube.FaceDown) || f == int(cube.FaceUp)) && direction.Vertical(face)
	case "skull":
		return face == cube.FaceDown && stateInt(states, "facing_direction") == int(cube.FaceUp)
	case "piston_arm":
		f := stateInt(states, "facing_direction")
		if f >= int(cube.FaceNorth) {
			f = int(cube.Face(f).Opposite())
		}
		return f == int(face)
	case "snow":
		return stateInt(states, "height") == snowFull
	case "grindstone":
		switch face {
		case cube.FaceUp:
			return stateString(states, "attachment") == "standing"
		case cube.FaceDown:
			return stateString(states, "attachment") == "hanging"
		}
	}
	return false
}

// HoldsDoor reports whether the top face of block holds a door's lower half. BDS
// asks there for a full-face hold, not the centre hold a torch needs: fences,
// walls, panes, bars, border blocks, decorated pots, chains, rods, heads and
// grindstones hold only a centre, while a composter's rim, which holds no torch,
// does hold a door. Every other block answers as it does for a torch.
func (t *Table) HoldsDoor(block uint32) bool {
	name := t.blocks.Name(block)
	switch t.rules[name] {
	case "ends":
		// Of the blocks with this rule, only these two use the plain block's
		// rule, which holds anything on its top.
		return name == blockname.SnifferEgg || name == blockname.StructureBlock
	case "chain", "rod", "skull", "grindstone":
		return false
	case "not_top":
		return true
	}
	return t.Supports(block, cube.FaceUp)
}

// stairsHold is a stair's full faces: its flat side, top or bottom, and its back.
func stairsHold(states map[string]any, face cube.Face) bool {
	upside := stateInt(states, "upside_down_bit") != 0
	switch face {
	case cube.FaceDown:
		return !upside
	case cube.FaceUp:
		return upside
	}
	c, ok := direction.FromEastFirst(stateInt(states, "weirdo_direction"))
	return ok && c.Face() == face
}

// trapdoorHolds is a trapdoor's flat side: its panel shut, or standing open.
func trapdoorHolds(states map[string]any, face cube.Face) bool {
	open := stateInt(states, "open_bit") != 0
	if direction.Vertical(face) {
		return !open && (stateInt(states, "upside_down_bit") != 0) == (face == cube.FaceUp)
	}
	c, ok := direction.FromEastFirst(stateInt(states, "direction"))
	return open && ok && c.Opposite().Face() == face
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
	return t.hang[name] || name == blockname.Hopper && stateInt(t.blocks.States(b), "facing_direction") == int(cube.FaceDown)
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
	if strings.HasSuffix(name, "_pressure_plate") {
		return t.DiodeSurvives(r, pos)
	}
	if name == blockname.Rail || name == blockname.GoldenRail || name == blockname.DetectorRail || name == blockname.ActivatorRail {
		return t.onFloor(r, pos)
	}
	if strings.HasSuffix(name, "_button") {
		b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
		return ok && t.Supports(b, clicked)
	}
	if name == blockname.StandingBanner || name == blockname.WallBanner || isSign(name) {
		return t.bannerHeld(r, pos, block)
	}
	if isHangingSign(name) {
		return t.hangingSignHeld(r, pos, block)
	}
	if isCake(name) {
		return t.solidMaterial(r, pos.Side(cube.FaceDown))
	}
	if name == blockname.FlowerPot {
		return t.onFloor(r, pos)
	}
	if name == blockname.Conduit {
		// Only on top of a block: one of solid material, or one that holds a block on its top.
		// A conduit never breaks when that block goes.
		return clicked == cube.FaceUp && (t.solidMaterial(r, pos.Side(cube.FaceDown)) || t.onFloor(r, pos))
	}
	if strings.HasSuffix(name, "candle") {
		// CandleBlockItem's useOn: the block below must hold it on its top.
		return t.onFloor(r, pos)
	}
	if isCluster(name) {
		return t.clusterMayPlace(r, pos, clicked)
	}
	if isFrame(name) {
		// ItemFrameBlock's mayPlace reads the face clicked, not the state: the state handed
		// in is still the item's default.
		return t.solidMaterial(r, pos.Side(clicked.Opposite()))
	}
	if name == blockname.TripwireHook {
		b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
		return ok && !direction.Vertical(clicked) && t.Supports(b, clicked)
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
// below it a top face that holds things, glowstone or a lamp.
func (t *Table) WireSurvives(r *world.Region, pos cube.Pos) bool {
	if b, ok := r.Block(pos, 1); ok {
		if n := t.blocks.Name(b); n == blockname.Water || n == blockname.FlowingWater {
			return false
		}
	}
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	if !ok {
		return false
	}
	if t.Supports(b, cube.FaceUp) {
		return true
	}
	n := t.blocks.Name(b)
	return n == blockname.Glowstone || n == blockname.RedstoneLamp || n == blockname.LitRedstoneLamp
}

// ButtonHeld is BDS's canSurvive for buttons: the block behind holds things on the face the
// button is on. What is not loaded counts as holding.
func (t *Table) ButtonHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	face := cube.Face(stateInt(t.blocks.States(block), "facing_direction")) //nolint:gosec // state values are small
	b, ok := r.Block(pos.Side(face.Opposite()), 0)
	return !ok || t.Supports(b, face)
}

// LeverHeld is BDS's canSurvive for levers (LeverBlock): the block behind holds
// things on the face the lever sits on, as a button's holder does. What is not loaded counts
// as holding.
func (t *Table) LeverHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	face := LeverFace(stateString(t.blocks.States(block), "lever_direction"))
	b, ok := r.Block(pos.Side(face.Opposite()), 0)
	return !ok || t.Supports(b, face)
}

// LeverHolder is where the block holding the lever at pos is.
func (t *Table) LeverHolder(pos cube.Pos, block uint32) cube.Pos {
	return pos.Side(LeverFace(stateString(t.blocks.States(block), "lever_direction")).Opposite())
}

// LeverFace is the face of its holder a lever with lever_direction state sits on: up on a
// floor, down under a ceiling, else the side it points out of.
func LeverFace(state string) cube.Face {
	switch state {
	case "up_north_south", "up_east_west":
		return cube.FaceUp
	case "down_north_south", "down_east_west":
		return cube.FaceDown
	}
	if c, ok := direction.Parse(state); ok {
		return c.Face()
	}
	return cube.FaceUp
}

// DiodeSurvives is BDS's canSurvive for repeaters and comparators: below them a
// top face that holds things.
func (t *Table) DiodeSurvives(r *world.Region, pos cube.Pos) bool {
	b, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.Supports(b, cube.FaceUp)
}

// Solid is the check for a solid block, as a ladder makes of what it leans on and
// a comparator of what it reads through.
func (t *Table) Solid(block uint32) bool { return t.solid[t.blocks.Name(block)] }

// torchMayPlace refuses a torch in a liquid (an underwater torch only in lava)
// and needs a holder on one of the sides or below. BDS looks at the clicked face
// only later, for which way the torch turns.
func (t *Table) torchMayPlace(r *world.Region, pos cube.Pos, name string) bool {
	if b, ok := r.Block(pos, 0); ok {
		switch t.blocks.Name(b) {
		case blockname.Lava, blockname.FlowingLava:
			return false
		case blockname.Water, blockname.FlowingWater:
			if name != blockname.UnderwaterTorch {
				return false
			}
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
		if b, ok := r.Block(pos.Side(f.Opposite()), 0); ok && t.Supports(b, f) {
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
	return "top"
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
	if n := t.blocks.Name(block); n == blockname.StandingBanner || strings.HasSuffix(n, "standing_sign") {
		return pos.Side(cube.FaceDown), true
	}
	f := stateInt(t.blocks.States(block), "facing_direction")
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

// hasRule reports whether survives has a rule for blocks named name: every other block
// survives any neighbour change.
func (t *Table) hasRule(name string) bool {
	return name == blockname.StandingBanner || name == blockname.WallBanner || isSign(name) || isCake(name) ||
		name == blockname.FlowerPot || isFrame(name) || isCluster(name) || isHangingSign(name) || t.kinds[name] != ""
}

// survives reports whether the block at pos still has its holder after the block
// at from changed. A holder in a chunk that is not loaded counts as there.
func (t *Table) survives(r *world.Region, pos, from cube.Pos, block uint32) bool {
	if int(block) < len(t.ruled) && !t.ruled[block] {
		return true
	}
	states := t.blocks.States(block)
	if n := t.blocks.Name(block); n == blockname.StandingBanner || n == blockname.WallBanner || isSign(n) {
		holder, ok := t.bannerHolder(pos, block)
		return from != holder || !loaded(r, holder) || (ok && t.solidMaterial(r, holder))
	}
	if isCake(t.blocks.Name(block)) {
		below := pos.Side(cube.FaceDown)
		return from != below || !loaded(r, below) || t.solidMaterial(r, below)
	}
	if t.blocks.Name(block) == blockname.FlowerPot {
		below := pos.Side(cube.FaceDown)
		return from != below || !loaded(r, below) || t.onFloor(r, pos)
	}
	if isFrame(t.blocks.Name(block)) {
		holder, ok := t.frameHolder(pos, block)
		return !ok || from != holder || !loaded(r, holder) || t.solidMaterial(r, holder)
	}
	if isCluster(t.blocks.Name(block)) {
		face, known := blockFace(stateString(states, statename.BlockFace))
		holder := pos.Side(face.Opposite())
		if !known || from != holder || !loaded(r, holder) {
			return true
		}
		b, ok := r.Block(holder, 0)
		return ok && t.Supports(b, face)
	}
	if isHangingSign(t.blocks.Name(block)) {
		above := pos.Side(cube.FaceUp)
		return from != above || !loaded(r, above) || t.hangingSignHeld(r, pos, block)
	}
	switch t.kinds[t.blocks.Name(block)] {
	case kindTorch:
		face := torchFaceOf(stateString(states, "torch_facing_direction"))
		holder := pos.Side(face.Opposite())
		if from != holder || !loaded(r, holder) {
			return true
		}
		return t.holdsTorch(r, holder, face)
	case kindLantern:
		if stateInt(states, "hanging") > 0 {
			return !loaded(r, pos.Side(cube.FaceUp)) || t.canHang(r, pos)
		}
		return !loaded(r, pos.Side(cube.FaceDown)) || t.onFloor(r, pos)
	case kindLadder:
		f := stateInt(states, "facing_direction")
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

// NeighbourChanged breaks a block whose holder is gone.
func (t *Ticker) NeighbourChanged(r *world.Region, pos, from cube.Pos, block uint32, layer uint8) {
	if layer == 0 && !t.table.survives(r, pos, from, block) {
		t.fall(r, pos, block)
		return
	}
	t.BlockTicker.NeighbourChanged(r, pos, from, block, layer)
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
	for f, name := range [...]string{"down", "up", "north", "south", "west", "east"} {
		if name == state {
			return cube.Face(f), true
		}
	}
	return 0, false
}

// clusterMayPlace is a cluster's mayPlace: the block behind the clicked face must hold it on that
// face, and the block below pos must not be a dirt path. BDS asks for full support here (centre
// and edge); Helix's support table has only the centre kind, which is also what a placed
// cluster needs to stay.
func (t *Table) clusterMayPlace(r *world.Region, pos cube.Pos, clicked cube.Face) bool {
	b, ok := r.Block(pos.Side(clicked.Opposite()), 0)
	if !ok || !t.Supports(b, clicked) {
		return false
	}
	below, ok := r.Block(pos.Side(cube.FaceDown), 0)
	return ok && t.blocks.Name(below) != blockname.GrassPath
}

// isCake reports whether name is a cake or a candle cake. BDS 1.26.60's CakeBlock and
// CandleCakeBlock canSurvive need a solid material below; both
// mayPlace and neighborChanged ask it. BDS breaks the block on a tick it schedules then
// (one tick); Helix breaks it at once.
func isCake(name string) bool {
	return name == blockname.Cake || strings.HasSuffix(name, "candle_cake")
}

// isFrame reports whether name is an item frame or a glow item frame.
func isFrame(name string) bool { return name == blockname.Frame || name == blockname.GlowFrame }

// frameHolder is the block an item frame hangs on, as ItemFrameBlock's mayPlace and
// neighbourChanged find it: the one behind it, away from where it faces. It needs solid
// material.
func (t *Table) frameHolder(pos cube.Pos, block uint32) (cube.Pos, bool) {
	f := stateInt(t.blocks.States(block), "facing_direction")
	if f < int(cube.FaceDown) || f > int(cube.FaceEast) {
		return cube.Pos{}, false
	}
	return pos.Side(cube.Face(f).Opposite()), true
}

// isSign reports whether name is a standing or wall sign, which SignBlock's canSurvive holds
// up the way a banner is: by solid material below or behind.
func isSign(name string) bool {
	return strings.HasSuffix(name, "standing_sign") || strings.HasSuffix(name, "wall_sign")
}

// isHangingSign reports whether name is a hanging sign.
func isHangingSign(name string) bool { return strings.HasSuffix(name, "_hanging_sign") }

// hangingSignHeld is HangingSignBlock's canSurvive: one hanging from a side always stays,
// one under a block needs something above to hang from. BDS asks the block above for its
// support type; Helix reads that as a lantern's rule (written from BDS 1.26.60, medium).
func (t *Table) hangingSignHeld(r *world.Region, pos cube.Pos, block uint32) bool {
	if stateInt(t.blocks.States(block), "hanging") == 0 {
		return true
	}
	return t.canHang(r, pos)
}
