package container

import (
	"math/bits"
	"strings"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/cube"
)

// BDS's numbers and names for a crafter.
const (
	// CrafterGridWidth is how many slots a row of a crafter's square grid has.
	CrafterGridWidth = 3
	// CrafterSize is how many slots a crafter has.
	CrafterSize = CrafterGridWidth * CrafterGridWidth
	// allCrafterSlots is every slot turned off.
	allCrafterSlots = 1<<CrafterSize - 1
	// crafterSlotsTag is the saved field of the slots turned off.
	crafterSlotsTag = "disabled_slots"
)

// Crafter is which slots of a crafter are turned off, a bit for each. The zero value has them
// all on. Runs: owner of its block.
type Crafter uint16

// SlotOff reports whether a slot is turned off.
func (c Crafter) SlotOff(slot int) bool { return c&(1<<slot) != 0 }

// Toggle turns a slot off, or on if it is off.
func (c *Crafter) Toggle(slot int) { *c ^= 1 << slot }

// Load takes the slots turned off out of a saved compound.
func (c *Crafter) Load(saved map[string]any) {
	v, _ := saved[crafterSlotsTag].(int16)
	*c = Crafter(v) & allCrafterSlots //nolint:gosec // masked
	delete(saved, crafterSlotsTag)
}

// Save writes the slots turned off.
func (c Crafter) Save(m map[string]any) { m[crafterSlotsTag] = int16(c) } //nolint:gosec // nine bits

// Takes is BDS's rule for an item put in a slot of a crafter that holds slots: never one turned
// off, an empty one always, and one holding the same item only if it is not full and no later
// slot that is on is empty or holds less of it. That spreads items evenly over the grid.
func (c Crafter) Takes(reg *registry.Registry, slots []item.Stack, slot int, s item.Stack) bool {
	if c.SlotOff(slot) {
		return false
	}
	cur := &slots[slot]
	if cur.Empty() {
		return true
	}
	if !cur.StacksWith(s) || cur.Count >= cur.MaxStack(reg) {
		return false
	}
	for i := slot + 1; i < CrafterSize; i++ {
		if c.SlotOff(i) {
			continue
		}
		if later := &slots[i]; later.Empty() || cur.Count > later.Count && later.StacksWith(*cur) {
			return false
		}
	}
	return true
}

// Signal is what a comparator reads from a crafter that holds slots, as BDS: how many are turned
// off or filled.
func (c Crafter) Signal(slots []item.Stack) int32 {
	if c == allCrafterSlots {
		return CrafterSize
	}
	n := bits.OnesCount16(uint16(c))
	for i := range slots[:CrafterSize] {
		if !slots[i].Empty() {
			n++
		}
	}
	return int32(n) //nolint:gosec // at most 18
}

// CrafterTilt is whether a crafter is placed level or facing down or up.
type CrafterTilt uint8

// The ways a crafter is placed.
const (
	// CrafterLevel faces a side, its top up.
	CrafterLevel CrafterTilt = iota
	// CrafterDown faces down, its top to a side.
	CrafterDown
	// CrafterUp faces up, its top to a side.
	CrafterUp
)

// crafterOrientations are BDS's values of the orientation state, by the side and then the tilt.
var crafterOrientations = map[cube.Face][CrafterUp + 1]string{
	cube.FaceNorth: {statename.ValueNorthUp, statename.ValueDownNorth, statename.ValueUpNorth},
	cube.FaceSouth: {statename.ValueSouthUp, statename.ValueDownSouth, statename.ValueUpSouth},
	cube.FaceWest:  {statename.ValueWestUp, statename.ValueDownWest, statename.ValueUpWest},
	cube.FaceEast:  {statename.ValueEastUp, statename.ValueDownEast, statename.ValueUpEast},
}

// CrafterOrientation is the orientation state of a crafter whose front, or whose top if it is
// tilted, is to a side.
func CrafterOrientation(side cube.Face, tilt CrafterTilt) string {
	return crafterOrientations[side][tilt]
}

// CrafterFront is the way a crafter with an orientation state faces, down if the state is not
// one of BDS's.
func CrafterFront(orientation string) cube.Face {
	first, _, _ := strings.Cut(orientation, "_")
	face, _ := direction.ParseFace(first)
	return face
}
