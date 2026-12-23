package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
)

// Shears on blocks, from BDS 1.26.60. Mining speed and wear are block_mining.go's and
// item_durability.go's, cutting trip wire circuit's. The item's use on a block
// carves pumpkins. Honeycomb from hives is block_beehive_use.go, shearing mobs their
// minecraft:interact (mob_interact.go) and shears in a dispenser item_shears_dispenseshears.go.

// carvedFacing is BDS's table from the face clicked to the carved face: the
// face carved looks out of the side clicked. The top and bottom have none, and BDS then
// places the carved pumpkin's default state.
var carvedFacing = [...]string{cube.FaceNorth: "north", cube.FaceSouth: "south", cube.FaceWest: "west", cube.FaceEast: "east"}

// useShearsOn is ShearsItem's use on a block: a pumpkin becomes a carved pumpkin facing the
// clicked side and throws out one pumpkin seed; the shears wear by 1 and the carve sound
// plays at the block's centre. False for any other block.
func (p *Player) useShearsOn(r *world.Region, clicked cube.Pos, face int32) bool {
	blocks := p.s.reg.Blocks
	b, ok := r.Block(clicked, 0)
	if !ok || blocks.Name(b) != blockname.Pumpkin {
		return false
	}
	carved, ok := blocks.Block(blockname.CarvedPumpkin)
	if !ok {
		return false
	}
	if f := int(face); f >= 0 && f < len(carvedFacing) && carvedFacing[f] != "" {
		states := map[string]any{}
		for k, v := range blocks.States(carved) {
			states[k] = v
		}
		states[statename.CardinalDirection] = carvedFacing[f]
		if id, ok := blocks.StateID(blockname.CarvedPumpkin, states); ok {
			carved = id
		}
	}
	if r.SetBlock(clicked, 0, carved) {
		r.UpdateNeighbours(clicked)
	}
	if seed, ok := p.s.NewItem(itemname.PumpkinSeeds, 1, 0); ok {
		d := NewBlockDrop(clicked, seed)
		p.s.spawnItemFor(r, d.Stack, d.Pos, d.Velocity, d.PickupDelay, 0)
	}
	p.hurtHeld(1)
	playSound(r, clicked, soundEvent{name: packet.SoundEventPumpkinCarve, pos: blockCenter(clicked), extra: -1}, nil)
	return true
}
