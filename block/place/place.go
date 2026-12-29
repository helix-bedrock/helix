// Package place is the state a block is placed in: facing, half, axis and so on, from who places it,
// the side clicked and the blocks around. Which rule and traits each block uses comes from
// helix-data's blocks.json (placement); what each rule does is here.
//
// API: advanced (the rules follow Minecraft versions).
package place

import (
	"maps"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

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

// Attachments of bells and grindstones: where each stands in placeOrders.
const (
	// attachStanding stands on a floor.
	attachStanding = iota
	// attachHanging hangs from a ceiling.
	attachHanging
	// attachSide leans on a side.
	attachSide
	// attachMultiple is a bell between two blocks.
	attachMultiple
)

// Placer is who places a block, as far as the rules look at it.
type Placer struct {
	// Pos is the placer's position, at its eyes.
	Pos mgl32.Vec3
	// Feet is the height of its feet, Height how tall its box is above them.
	Feet, Height float32
	// Yaw is the way it looks, in degrees.
	Yaw float32
}

// near reports whether the placer stands within one block of at in x and z.
func (p Placer) near(at cube.Pos) bool {
	in := world.BlockAt(p.Pos)
	return beside(at[0], in[0]) && beside(at[2], in[2])
}

// beside reports whether a and b are the same or next to each other.
func beside(a, b int) bool { return a-b <= 1 && b-a <= 1 }

// Click is where a block is placed and which side of its neighbour was clicked for it.
type Click struct {
	// Pos is where the block goes.
	Pos cube.Pos
	// Face is the side clicked.
	Face cube.Face
	// Point is where on the clicked block, 0 to 1 on each axis.
	Point mgl32.Vec3
}

// Table is the rule of every block. It does not change after New, so any region may read it.
type Table struct {
	_ struct{} `image:"-"` // the same for good: never part of a world's image (debug/playback)

	blocks *registry.Blocks
	attach *attach.Table
	// rules are helix-data's blocks.json (placement), by block name.
	rules map[string]data.Placement
}

// New loads the rules for blocks; holders says what torches, lanterns, ladders and bells hold on to.
func New(blocks *registry.Blocks, holders *attach.Table) (*Table, error) {
	rules, err := data.PlacementData()
	if err != nil {
		return nil, err
	}
	return &Table{blocks: blocks, attach: holders, rules: rules}, nil
}

// State is the state block is placed in: block itself when it has no rule. Runs: r's region.
func (t *Table) State(r *world.Region, by Placer, click Click, block uint32) uint32 {
	name := t.blocks.Name(block)
	how, ok := t.rules[name]
	if !ok {
		return block
	}
	s := &state{Table: t, by: by, click: click, r: r, name: name, states: maps.Clone(t.blocks.States(block))}
	for _, trait := range how.Traits {
		s.trait(trait)
	}
	s.rule(how.Rule)
	if id, ok := t.blocks.StateID(name, s.states); ok {
		return id
	}
	return block
}

// state is the state being built for a placement.
type state struct {
	*Table
	by    Placer
	click Click
	r     *world.Region
	// name is the block's name, states its states so far.
	name   string
	states map[string]any
}

// set sets state key to value index v, in the state's own type: a name
// for string states, a byte for bits, an int otherwise. A block without
// the state is left as it is.
func (s *state) set(key string, v int) {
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
func (s *state) get(states map[string]any, key string) int {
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

// beyond reports whether the block goes below or above the placer's box, with the placer within one
// block of it in x and z.
func (s *state) beyond() (below, above bool) {
	y := float32(s.click.Pos[1])
	near := s.by.near(s.click.Pos)
	return near && s.by.Feet > y, near && y > s.by.Feet+s.by.Height
}

// lookFacing is the six-way facing of blocks that face the player: up or
// down when the player stands within one block of it horizontally and the
// block is above or below the player's box, else side. aboveIsUp says whether
// a block above the player faces up (the observer) or down (the rest).
func (s *state) lookFacing(side cube.Face, aboveIsUp bool) cube.Face {
	switch below, above := s.beyond(); {
	case below && !aboveIsUp, above && aboveIsUp:
		return cube.FaceUp
	case below, above:
		return cube.FaceDown
	}
	return side
}

// commandEyeAbove is how far above the block the placer's eye must be for a command block to
// face up, as BDS.
const commandEyeAbove = 2.0

// commandFacing is BDS's command block placement: a placer within a block of the target in x
// and z faces it up when their eye is more than 2 above the block and down when the block is
// above their eye; otherwise it takes side, from the placer's yaw. Which way side turns
// (toward or away from the placer) is as the dispenser's here, not checked against BDS.
func (s *state) commandFacing(side cube.Face) cube.Face {
	if !s.by.near(s.click.Pos) {
		return side
	}
	y := float32(s.click.Pos[1])
	switch eye := s.by.Pos[1]; {
	case eye-y > commandEyeAbove:
		return cube.FaceUp
	case y > eye:
		return cube.FaceDown
	}
	return side
}

// crafter turns a crafter as BDS places it. Its side is the opposite of the way
// the player looks: looking down at it or up at it from close by turns the crafter to the
// player, with the top as the way the player faces.
func (s *state) crafter(side cube.Face) {
	tilt := container.CrafterLevel
	switch below, above := s.beyond(); {
	case below:
		tilt = container.CrafterUp
	case above:
		tilt = container.CrafterDown
	}
	s.states[statename.Orientation] = container.CrafterOrientation(side, tilt)
}

// top is BDS's vertical half rule: the top half when the bottom face of a
// block was clicked, or the upper half of a side.
func (s *state) top() int {
	f := s.click.Face
	if f == cube.FaceDown || f != cube.FaceUp && s.click.Point[1] > 0.5 {
		return 1
	}
	return 0
}

// trait applies one of BDS's placement traits.
func (s *state) trait(t data.PlacementTrait) {
	switch t.Kind {
	case data.TraitCardinal:
		s.set(direction.CardinalState, int(direction.FromSteps((s.by.Yaw-t.Offset)/90+0.5)))
	case data.TraitFacing:
		s.set(statename.MinecraftFacingDirection, int(s.lookFacing(direction.FromSteps((s.by.Yaw-t.Offset)/90+0.5).Face(), true)))
	case data.TraitVerticalHalf:
		s.set(statename.VerticalHalf, s.top())
	case data.TraitBlockFace:
		s.set(statename.BlockFace, int(s.click.Face))
	}
}

// rule applies the block's own getPlacementBlock.
func (s *state) rule(rule string) {
	face := s.click.Face
	look := direction.FromYaw(s.by.Yaw)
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
		s.set(statename.FacingDirection, int(s.lookFacing(direction.FromSteps((s.by.Yaw-180)*4/360+0.5).Opposite().Face(), false)))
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
		hangs := 0
		if s.attach.LanternHangs(s.r, s.click.Pos, face) {
			hangs = 1
		}
		s.set(statename.Hanging, hangs)
	case data.PlaceTorch:
		s.states[statename.TorchFacingDirection] = attach.TorchState(s.attach.TorchFace(s.r, s.click.Pos, face))
	case data.PlaceLadder:
		if f, ok := s.attach.LadderFace(s.r, s.click.Pos, face); ok {
			s.set(statename.FacingDirection, int(f))
		}
	case data.PlaceEndRod:
		s.endRod(face)
	case data.PlacePending:
		if s.name == blockname.Crafter {
			s.crafter(look.Opposite().Face())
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
func (s *state) lever(face cube.Face, look direction.Cardinal) {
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
func (s *state) endRod(face cube.Face) {
	behind, ok := s.r.Block(s.click.Pos.Side(face.Opposite()), 0)
	if ok && s.blocks.Name(behind) == s.name && s.get(s.blocks.States(behind), statename.FacingDirection) == int(face) {
		face = face.Opposite()
	}
	s.set(statename.FacingDirection, int(face))
}

// holds reports whether side of the block at pos holds what is attached to it.
func (s *state) holds(pos cube.Pos, side cube.Face) bool {
	b, ok := s.r.Block(pos, 0)
	return ok && s.attach.Supports(b, side)
}

// attached is BDS's bell and grindstone: standing on a floor, hanging
// from a ceiling (both turned by the player's yaw) or on a side; a bell
// between two blocks is "multiple".
func (s *state) attached(face cube.Face, look direction.Cardinal, bell bool) {
	switch face {
	case cube.FaceDown:
		s.set(statename.Attachment, attachHanging)
		s.set(statename.Direction, int(look.Opposite()))
	case cube.FaceUp:
		s.set(statename.Attachment, attachStanding)
		s.set(statename.Direction, int(look.Opposite()))
	default:
		a := attachSide
		if bell && s.holds(s.click.Pos.Side(face), face.Opposite()) {
			a = attachMultiple
		}
		s.set(statename.Attachment, a)
		side, _ := direction.Of(face)
		s.set(statename.Direction, int(side))
	}
}
