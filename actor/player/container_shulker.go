package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/blockfamily"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/item"

	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Shulker box rules from BDS 1.26.60. Its block actor is a chest's (ctor) with these
// differences.
const (
	shulkerFacingTag = "facing"
	// shulkerDefaultFacing is the side a new box opens to until it is placed: up.
	shulkerDefaultFacing = uint8(cube.FaceUp)
	// shulkerLidSpeed is how far the lid moves per tick, half a chest's.
	shulkerLidSpeed = 0.05
	// shulkerLidHeight is how high in the block it opens to the lid reaches.
	shulkerLidHeight = 0.5
	// shulkerPushShrink is how much the lid's box is shrunk on every side before looking for
	// entities in it.
	shulkerPushShrink = 1e-6
)

// isShulkerBox reports whether a block or item is a shulker box of any colour. These are what
// BDS keeps out of a box (its list, read by).
func isShulkerBox(name string) bool {
	return name == blockname.UndyedShulkerBox || blockfamily.ShulkerBox.Has(name)
}

// lidSpeed is how far the lid moves per tick.
func (c *Chest) lidSpeed() float32 {
	if c.shulker {
		return shulkerLidSpeed
	}
	return chestLidSpeed
}

// shulkerCanOpen is BDS's check for a box (with the box of): the lower half
// of the block the lid opens into must be free of collision boxes of any block but this one.
// Whichever way it opens, that box is the same shape.
func (c *Chest) shulkerCanOpen(r *world.Region, pos cube.Pos) bool {
	at := pos
	if c.facing <= uint8(cube.FaceEast) {
		at = pos.Side(cube.Face(c.facing))
	}
	// A block below can reach up into it, as a fence does.
	for x := at[0] - 1; x <= at[0]+1; x++ {
		for y := at[1] - 1; y <= at[1]; y++ {
			for z := at[2] - 1; z <= at[2]+1; z++ {
				b := cube.Pos{x, y, z}
				if b == pos {
					continue
				}
				block, ok := r.Block(b, 0)
				if !ok {
					continue
				}
				for _, box := range c.s.shapes().At(r, b, block) {
					if shulkerLidHits(box, float32(x-at[0]), float32(y-at[1]), float32(z-at[2])) {
						return false
					}
				}
			}
		}
	}
	return true
}

// shulkerPush is BDS's push of an open shulker box's lid, every tick the lid is not shut:
// the block grown towards its facing by how far the lid stood before this tick's move,
// 1 - (1 - lid)^3 of shulkerLidHeight, moves every entity a piston would push that is in it
// out along the facing, by the actor move, so blocks stop it. Runs: owner of the box's chunk.
func (c *Chest) shulkerPush(r *world.Region, pos cube.Pos, lid float32) {
	face := cube.Face(c.facing)
	if c.facing > uint8(cube.FaceEast) {
		face = cube.FaceUp
	}
	shut := 1 - lid
	ext := (1 - shut*shut*shut) * shulkerLidHeight
	lo := blockVec(pos)
	hi := lo.Add(mgl32.Vec3{1, 1, 1})
	axis, sign := shulkerAxis(face)
	if sign > 0 {
		hi[axis] += ext
	} else {
		lo[axis] -= ext
	}
	// As BDS, entities only touching the box are left alone.
	in := mgl32.Vec3{shulkerPushShrink, shulkerPushShrink, shulkerPushShrink}
	qLo, qHi := lo.Add(in), hi.Sub(in)
	c.pushed = r.AppendEntitiesIn(c.pushed[:0], qLo[0]-1, qLo[2]-1, qHi[0]+1, qHi[2]+1)
	for _, e := range c.pushed {
		eLo, eHi, _, ok := c.s.PistonBox(e)
		if !ok || !shape.Overlaps(qLo, qHi, eLo, eHi) {
			continue
		}
		var by mgl32.Vec3
		if sign > 0 {
			by[axis] = hi[axis] - eLo[axis]
		} else {
			by[axis] = lo[axis] - eHi[axis]
		}
		if by[axis] != 0 {
			c.s.PistonPush(r, e, circuit.Push{By: by})
		}
	}
}

// shulkerAxis is the axis a face points along, and +1 or -1 for which way.
func shulkerAxis(face cube.Face) (axis int, sign float32) {
	switch face {
	case cube.FaceDown:
		return 1, -1
	case cube.FaceUp:
		return 1, 1
	case cube.FaceNorth:
		return 2, -1
	case cube.FaceSouth:
		return 2, 1
	case cube.FaceWest:
		return 0, -1
	}
	return 0, 1
}

// shulkerLidHits reports whether a box of a block x, y, z from the lid's block overlaps the lid.
func shulkerLidHits(box registry.Box, x, y, z float32) bool {
	return box[3]+x > 0 && box[0]+x < 1 && box[5]+z > 0 && box[2]+z < 1 && box[4]+y > 0 && box[1]+y < shulkerLidHeight
}

// placedFrom is what BDS's block item does to a placed box: it opens towards the
// clicked side, and takes the item's contents and name. Runs: owner of its chunk.
func (c *Chest) placedFrom(r *world.Region, pl *Placement) {
	if pl.Face >= int32(cube.FaceDown) && pl.Face <= int32(cube.FaceEast) {
		c.facing = uint8(pl.Face) //nolint:gosec // checked just here
	}
	c.changed = true
	if h := item.ContentsIn(pl.Item.Tag); h != nil && h.OnDisk() {
		c.holdFrom(h)
	}
	for _, item := range item.Compounds(pl.Item.Tag[nbtkey.Items]) {
		if slot, ok := item[nbtkey.Slot].(uint8); ok && int(slot) < chestSize {
			c.items[slot] = c.s.loadedItem(item)
		}
	}
	if display, ok := pl.Item.Tag[nbtkey.Display].(map[string]any); ok {
		if name, ok := display[nbtkey.Name].(string); ok {
			if c.saved == nil {
				c.saved = map[string]any{}
			}
			c.saved[nbtkey.CustomName] = name
		}
	}
	r.SaveBlockEntity(pl.Pos)
}

// shulkerDrops gives the box dropped from pos what the box held, and its name. Call it before
// the block goes. Other drops are left as they are. Runs: owner of the chunk of pos.
func (s *Host) shulkerDrops(r *world.Region, pos cube.Pos, items []ItemStack) []ItemStack {
	c := s.chestAt(r, pos)
	if c == nil || !c.shulker {
		return items
	}
	if c.boxHeld != nil {
		return c.dropsHeld(items)
	}
	c.Warm(pos)
	held := []any{}
	for i, it := range c.items {
		if !it.Empty() {
			held = append(held, it.NBT(i, true))
		}
	}
	name, _ := c.saved[nbtkey.CustomName].(string)
	for i := range items {
		if !isShulkerBox(items[i].Name) {
			continue
		}
		if len(held) > 0 {
			items[i] = items[i].WithTag(nbtkey.Items, item.PackItems(held))
		}
		if name != "" {
			items[i] = items[i].WithTag(nbtkey.Display, map[string]any{nbtkey.Name: name})
		}
	}
	return items
}

// shulkerInShulker reports whether the running request would put a box in the open box. Only
// slots it changed count, so a box already inside from an old save can still be taken out.
func (p *Player) shulkerInShulker() bool {
	work := p.requests.work.open
	if len(work) == 0 {
		return false
	}
	r := p.entity.Region()
	if r == nil {
		return false
	}
	c := p.windowChest(r)
	if c == nil || !c.shulker {
		return false
	}
	for i := range min(len(work), chestSize) {
		if isShulkerBox(work[i].Name) && work[i].NetID != c.items[i].NetID {
			return true
		}
	}
	return false
}
