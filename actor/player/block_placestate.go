package player

import (
	"maps"
	"math"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// The placement rules of BDS 1.26.60's getPlacementBlock: which rule and
// traits each block uses comes from helix-data's blocks.json (placement); what
// each rule does is below. Research notes are private.

// cardinalNames is direction's state values, for placeOrders.
var cardinalNames = direction.Names()

// The value order BDS uses for the string states placement sets.
var placeOrders = map[string][]string{
	direction.CardinalState:            cardinalNames[:],
	statename.BlockFace:                {statename.ValueDown, statename.ValueUp, statename.ValueNorth, statename.ValueSouth, statename.ValueWest, statename.ValueEast},
	statename.MinecraftFacingDirection: {statename.ValueDown, statename.ValueUp, statename.ValueNorth, statename.ValueSouth, statename.ValueWest, statename.ValueEast},
	statename.VerticalHalf:             {statename.ValueBottom, statename.ValueTop},
	statename.PillarAxis:               {statename.ValueY, statename.ValueX, statename.ValueZ},
	statename.Attachment:               {statename.ValueStanding, statename.ValueHanging, statename.ValueSide, statename.ValueMultiple},
	statename.LeverDirection:           {statename.ValueDownEastWest, statename.ValueEast, statename.ValueWest, statename.ValueSouth, statename.ValueNorth, statename.ValueUpNorthSouth, statename.ValueUpEastWest, statename.ValueDownNorthSouth},
}

// Attachments of bells and grindstones.
const (
	attachStanding = iota
	attachHanging
	attachSide
	attachMultiple
)

// placeState is the state being built for a placement.
type placeState struct {
	pl     *Placement
	r      *world.Region
	name   string
	states map[string]any
	yaw    float32
	// feet is the placing player's feet height, for its box.
	feet float32
}

// set sets state key to value index v, in the state's own type: a name
// for string states, a byte for bits, an int otherwise. A block without
// the state is left as it is.
func (s *placeState) set(key string, v int) {
	switch s.states[key].(type) {
	case string:
		if order := placeOrders[key]; v >= 0 && v < len(order) {
			s.states[key] = order[v]
		}
	case uint8:
		s.states[key] = uint8(v) //nolint:gosec // state values are small
	case int32:
		s.states[key] = int32(v) //nolint:gosec // state values are small
	}
}

// get returns state key's value index, -1 if the block has none.
func (s *placeState) get(states map[string]any, key string) int {
	switch v := states[key].(type) {
	case string:
		for i, o := range placeOrders[key] {
			if o == v {
				return i
			}
		}
	case uint8:
		return int(v)
	case int32:
		return int(v)
	}
	return -1
}

// lookFacing is the six-way facing of blocks that face the player: up or
// down when the player stands within one block of it horizontally and the
// block is above or below the player's box, else side. aboveIsUp says whether
// a block above the player faces up (the observer) or down (the rest).
func (s *placeState) lookFacing(side cube.Face, aboveIsUp bool) cube.Face {
	pos, at := s.pl.Player.entity.Position(), s.pl.Pos
	near := abs(at[0]-int(math.Floor(float64(pos[0])))) <= 1 && abs(at[2]-int(math.Floor(float64(pos[2])))) <= 1
	y := float32(at[1])
	inBox := s.feet <= y && y <= s.feet+playerHeight
	if !near || inBox {
		return side
	}
	below := s.feet > y
	if below != aboveIsUp {
		return cube.FaceUp
	}
	return cube.FaceDown
}

// commandEyeAbove is how far above the block the placer's eye must be for a command block to
// face up, as BDS.
const commandEyeAbove = 2.0

// commandFacing is BDS's command block placement: a placer within a block of the target in x
// and z faces it up when their eye is more than 2 above the block and down when the block is
// above their eye; otherwise it takes side, from the placer's yaw. Which way side turns
// (toward or away from the placer) is as the dispenser's here, not checked against BDS.
func (s *placeState) commandFacing(side cube.Face) cube.Face {
	pos, at := s.pl.Player.entity.Position(), s.pl.Pos
	near := abs(at[0]-int(math.Floor(float64(pos[0])))) <= 1 && abs(at[2]-int(math.Floor(float64(pos[2])))) <= 1
	if !near {
		return side
	}
	y := float32(at[1])
	switch eye := pos[1]; {
	case eye-y > commandEyeAbove:
		return cube.FaceUp
	case y > eye:
		return cube.FaceDown
	}
	return side
}

// abs is v without its sign.
func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// top is BDS's vertical half rule: the top half when the bottom face of a
// block was clicked, or the upper half of a side.
func (s *placeState) top() int {
	f := cube.Face(s.pl.Face)
	if f == cube.FaceDown || f != cube.FaceUp && s.pl.ClickPos[1] > 0.5 {
		return 1
	}
	return 0
}

// vanillaPlaceState is BDS's getPlacementBlock: a block behaviour's rule
// first, else the block's rule and traits from BDS's table.
func vanillaPlaceState(pl *Placement) (uint32, bool) {
	p := pl.Player
	blocks := p.s.reg.Blocks
	name := blocks.Name(pl.Block)
	if f, r := p.s.farm, p.entity.Region(); f != nil && r != nil && pl.Item.Name == blockname.Bamboo {
		if sapling, ok := f.BambooPlacement(r, pl.Pos); ok {
			return sapling, true
		}
	}
	if s, ok := p.s.game.blocks.Get()[name].(PlacementStater); ok {
		return s.PlacementState(pl)
	}
	if k, ok := pileOf(name); ok && !k.lands {
		return k.place(pl)
	}
	if isDripstone(name) {
		return dripstoneState(pl, name)
	}
	how, ok := p.s.game.placement[name]
	r := p.entity.Region()
	if !ok || r == nil {
		return pl.Block, true
	}
	s := &placeState{pl: pl, r: r, name: name, states: maps.Clone(blocks.States(pl.Block)),
		yaw: p.entity.Rotation().Yaw, feet: p.feet()[1]}
	for _, t := range how.Traits {
		s.trait(t)
	}
	s.rule(how.Rule)
	if id, ok := blocks.StateID(name, s.states); ok {
		return id, true
	}
	return pl.Block, true
}

// trait applies one of BDS's placement traits.
func (s *placeState) trait(t data.PlacementTrait) {
	switch t.Kind {
	case data.TraitCardinal:
		s.set(direction.CardinalState, int(direction.FromSteps((s.yaw-t.Offset)/90+0.5)))
	case data.TraitFacing:
		s.set(statename.MinecraftFacingDirection, int(s.lookFacing(direction.FromSteps((s.yaw-t.Offset)/90+0.5).Face(), true)))
	case data.TraitVerticalHalf:
		s.set(statename.VerticalHalf, s.top())
	case data.TraitBlockFace:
		s.set(statename.BlockFace, int(s.pl.Face))
	}
}

// rule applies the block's own getPlacementBlock.
func (s *placeState) rule(rule string) {
	face := cube.Face(s.pl.Face)
	look := direction.FromYaw(s.yaw)
	side, onSide := direction.Of(face)
	switch rule {
	case data.PlaceStairs:
		s.set(statename.WeirdoDirection, look.EastFirst())
		s.set(statename.UpsideDownBit, s.top())
	case data.PlacePillar:
		s.set(statename.PillarAxis, int(direction.AxisOf(face)))
	case data.PlaceTrapdoor:
		s.set(statename.Direction, look.Opposite().EastFirst())
		s.set(statename.UpsideDownBit, s.top())
	case data.PlaceGlazedTerracotta:
		s.set(statename.FacingDirection, int(look.Opposite().Face()))
	case data.PlaceSkull:
		// The skull item sets the face clicked: up stands it on the block, turned by its
		// block entity; a side hangs it there.
		s.set(statename.FacingDirection, int(face))
	case data.PlaceFaceFacing:
		s.set(statename.FacingDirection, int(face))
	case data.PlaceLeaves:
		s.set(statename.PersistentBit, 1)
	case data.PlaceLookFacing:
		if circuit.IsCommandBlock(s.name) {
			s.set(statename.FacingDirection, int(s.commandFacing(look.Opposite().Face())))
			break
		}
		s.set(statename.FacingDirection, int(s.lookFacing(look.Opposite().Face(), false)))
	case data.PlacePiston:
		s.set(statename.FacingDirection, int(s.lookFacing(direction.FromSteps((s.yaw-180)*4/360+0.5).Opposite().Face(), false)))
	case data.PlaceYawDirection:
		s.set(statename.Direction, int(look))
	case data.PlaceYawDirectionOffset:
		s.set(statename.Direction, int(look.Opposite()))
	case data.PlaceVault:
		s.set(direction.CardinalState, int(look.Opposite()))
	case data.PlaceTripwireHook:
		if onSide {
			s.set(statename.Direction, int(side))
		}
	case data.PlaceCocoa:
		// BDS treats the top and bottom as north.
		if !onSide {
			side = direction.North
		}
		s.set(statename.Direction, side.NorthFirst())
	case data.PlaceHopper:
		if face != cube.FaceDown {
			s.set(statename.FacingDirection, int(face.Opposite()))
		}
	case data.PlaceVine:
		if onSide {
			s.set(statename.VineDirectionBits, int(side.Opposite().VineBit()))
		}
	case data.PlaceLever:
		s.lever(face, look)
	case data.PlaceLantern:
		s.set(statename.Hanging, b2i(s.pl.Player.s.attach.LanternHangs(s.r, s.pl.Pos, face)))
	case data.PlaceTorch:
		s.states[statename.TorchFacingDirection] = attach.TorchState(s.pl.Player.s.attach.TorchFace(s.r, s.pl.Pos, face))
	case data.PlaceLadder:
		if f, ok := s.pl.Player.s.attach.LadderFace(s.r, s.pl.Pos, face); ok {
			s.set(statename.FacingDirection, int(f))
		}
	case data.PlaceEndRod:
		s.endRod(face)
	case data.PlacePending:
		if s.name == blockname.Crafter {
			s.crafter()
		}
		if s.name == blockname.Lectern {
			s.set(direction.CardinalState, int(look.Opposite()))
		}
	case data.PlaceBell, data.PlaceGrindstone:
		s.attached(face, look, rule == data.PlaceBell)
	}
}

// Lever directions on floors and ceilings.
const (
	leverDownEastWest   = 0
	leverUpNorthSouth   = 5
	leverUpEastWest     = 6
	leverDownNorthSouth = 7
)

// lever is BDS's lever: the face clicked, and on a floor or ceiling the
// axis the player looks along.
func (s *placeState) lever(face cube.Face, look direction.Cardinal) {
	side, onSide := direction.Of(face)
	odd := !look.FacesZ()
	switch {
	case face == cube.FaceDown && odd:
		s.set(statename.LeverDirection, leverDownNorthSouth)
	case face == cube.FaceDown:
		s.set(statename.LeverDirection, leverDownEastWest)
	case face == cube.FaceUp && odd:
		s.set(statename.LeverDirection, leverUpEastWest)
	case face == cube.FaceUp:
		s.set(statename.LeverDirection, leverUpNorthSouth)
	case onSide:
		// The sides come after down_east_west in the east-first numbering.
		s.set(statename.LeverDirection, side.EastFirst()+1)
	}
}

// endRod is BDS's end rod: facing the clicked face, flipped when it is
// put on the end of an end rod facing the same way.
func (s *placeState) endRod(face cube.Face) {
	behind, ok := s.r.Block(s.pl.Pos.Side(face.Opposite()), 0)
	blocks := s.pl.Player.s.reg.Blocks
	if ok && blocks.Name(behind) == s.name && s.get(blocks.States(behind), statename.FacingDirection) == int(face) {
		face = face.Opposite()
	}
	s.set(statename.FacingDirection, int(face))
}

// holds reports whether side of the block at pos holds what is attached to it.
func (s *placeState) holds(pos cube.Pos, side cube.Face) bool {
	b, ok := s.r.Block(pos, 0)
	return ok && s.pl.Player.s.attach.Supports(b, side)
}

// attached is BDS's bell and blockname.Grindstone: standing on a floor, hanging
// from a ceiling (both turned by the player's yaw) or on a side; a bell
// between two blocks is "multiple".
func (s *placeState) attached(face cube.Face, look direction.Cardinal, bell bool) {
	switch face {
	case cube.FaceDown:
		s.set(statename.Attachment, attachHanging)
		s.set(statename.Direction, int(look.Opposite()))
	case cube.FaceUp:
		s.set(statename.Attachment, attachStanding)
		s.set(statename.Direction, int(look.Opposite()))
	default:
		a := attachSide
		if bell && s.holds(s.pl.Pos.Side(face), face.Opposite()) {
			a = attachMultiple
		}
		s.set(statename.Attachment, a)
		side, _ := direction.Of(face)
		s.set(statename.Direction, int(side))
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
