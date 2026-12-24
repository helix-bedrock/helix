package player

import (
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// The room a chest's lid needs to open.
const (
	// chestLidHeight is how far above the block below it the lid needs room,
	// chestLidInset how far in from the sides.
	chestLidHeight = 0.5
	chestLidInset  = 0.0625
)

// addViewer is BDS's start open: the first viewer opens the lid.
func (c *Chest) addViewer(r *world.Region, p *Player) {
	if slices.Contains(c.viewers, p) {
		return
	}
	c.viewers = append(c.viewers, p)
	c.open = true
	c.viewersChanged(r)
	c.shulkerCircuit(r, true)
	if len(c.viewers) == 1 && c.mobViewers == 0 {
		c.blockEvent(r)
		c.barrelOpen(r, true)
	}
}

// removeViewer is BDS's stop open: the last viewer closes the lid.
func (c *Chest) removeViewer(r *world.Region, p *Player) {
	i := slices.Index(c.viewers, p)
	if i < 0 {
		return
	}
	c.viewers = slices.Delete(c.viewers, i, i+1)
	c.viewersChanged(r)
	c.shulkerCircuit(r, false)
	if len(c.viewers) == 0 && c.mobViewers == 0 {
		c.open = false
		c.blockEvent(r)
		c.barrelOpen(r, false)
	}
}

// closeViewers closes the window of everyone with the chest open. BDS only clears
// its list and leaves their windows up showing the chest as it was; Helix closes
// them, because a window with no chest behind it must not take items.
func (c *Chest) closeViewers(r *world.Region) {
	if len(c.viewers) == 0 {
		return
	}
	for _, v := range slices.Clone(c.viewers) {
		c.removeViewer(r, v)
		// One who just moved to another region closes itself on its next tick.
		if v.entity != nil && v.entity.Region() == r {
			v.closeWindow(r, true)
		}
	}
}

// useChest is what clicking a chest does: it is taken whether or not the chest
// opens. BDS always has a block entity here; a chest placed before Helix had them
// gets one now, so old test worlds still work.
func (p *Player) useChest(r *world.Region, u *BlockUse) bool {
	c := p.s.chestAt(r, u.Pos)
	if c == nil {
		if spec := machineSpecs[p.s.reg.Blocks.Name(u.Block)]; spec != nil {
			c = p.s.newMachine(u.Pos, spec)
		} else {
			c = &Chest{s: p.s, pos: u.Pos, lead: true, ender: p.s.chests.kind[u.Block] == chestEnder, shulker: p.s.chests.kind[u.Block] == chestShulker, facing: shulkerDefaultFacing}
		}
		if !r.SetBlockEntity(u.Pos, c) {
			return false
		}
	}
	if !p.abilities.Flag(AbilityOpenContainers) {
		return true
	}
	if p.window.open {
		return true
	}
	// A cold chest's items are read on a worker first, so a chest in a giant chunk does
	// not stall the tick; the window opens once they are back.
	pos := u.Pos
	if !c.whenWarm(r, func(r *world.Region) { p.openWhenWarm(r, c, pos) }) {
		return true
	}
	p.openChestChecked(r, c, pos)
	return true
}

// openWhenWarm opens c for p once its items are back, if p is still here, has no window
// open and c is still at pos.
func (p *Player) openWhenWarm(r *world.Region, c *Chest, pos cube.Pos) {
	if p.entity == nil || p.entity.Region() != r || p.window.open || p.s.chestAt(r, pos) != c {
		return
	}
	p.openChestChecked(r, c, pos)
}

// openChestChecked opens c unless the block above stops a lid or a plugin refuses it.
func (p *Player) openChestChecked(r *world.Region, c *Chest, pos cube.Pos) {
	blocked := !c.canOpen(r, pos)
	if o := c.mate(r); o != nil && !o.canOpen(r, o.pos) {
		blocked = true
	}
	o := p.chestOpening(r, c, pos)
	o.blocked = blocked
	if p.mayOpen(r, &o) {
		p.openChest(r, c, pos)
	}
}

// chestOpening is the window a chest opens.
func (p *Player) chestOpening(r *world.Region, c *Chest, pos cube.Pos) windowOpening {
	inv := c.Inventory(r)
	if c.ender {
		inv = p.EnderChest()
	}
	return windowOpening{kind: c.Kind(), window: c.windowType(), pos: pos, entity: -1, inv: inv, chest: c}
}

// canOpen is BDS's check of the block above: listed blocks never stop the lid, any
// other does if a collision box of it reaches the lid. Cats come with mobs.
func (c *Chest) canOpen(r *world.Region, pos cube.Pos) bool {
	if c.machine != nil {
		return true
	}
	if c.shulker {
		return c.shulkerCanOpen(r, pos)
	}
	above, ok := r.Block(pos.Side(cube.FaceUp), 0)
	if !ok || c.s.chests.clear[above] {
		return true
	}
	for _, box := range c.s.shapes().At(r, pos.Side(cube.FaceUp), above) {
		if chestLidHits(box) {
			return false
		}
	}
	return true
}

// chestLidHits reports whether a box of the block above overlaps the open lid.
func chestLidHits(box registry.Box) bool {
	const far = 1 - chestLidInset
	// A box runs from its first three numbers (x, y, z) to its last three.
	return box[3] > chestLidInset && box[0] < far && box[5] > chestLidInset && box[2] < far &&
		box[4] > 0 && box[1] < chestLidHeight
}

// openChest opens the window as BDS's openContainer does: refused while one is
// open, the next window ID, ContainerOpen at the clicked block, then the contents.
func (p *Player) openChest(r *world.Region, c *Chest, pos cube.Pos) {
	if p.window.open {
		return
	}
	lead, _ := c.halves(r)
	c.unpackHalves(r, p)
	o := p.chestOpening(r, c, pos)
	p.showWindow(r, &o)
	lead.addViewer(r, p)
	if c.furnace != nil {
		c.furnace.showAll(p)
	}
	if c.brewing != nil {
		c.brewing.showAll(p)
	}
}

// leaveChest takes the player off its chest's viewers and closes the window. A chest
// that is no longer in this region is told on its own tick.
func (p *Player) leaveChest(r *world.Region, serverSide bool) {
	w := &p.window
	if w.inv == nil {
		return
	}
	if w.menu != nil {
		p.closeWindow(r, serverSide)
		return
	}
	pos, dim := w.pos, w.dim
	cart, boat := w.cart, w.boat
	p.closeWindow(r, serverSide)
	if boat != nil {
		if c := boat.chest; c != nil {
			p.runWith(boat.entity, func(o *world.Region) { c.removeViewer(o, p) })
		}
		return
	}
	if cart != nil {
		if c := cart.chest; c != nil {
			p.runWith(cart.entity, func(o *world.Region) { c.removeViewer(o, p) })
		}
		return
	}
	if r != nil {
		if c := p.s.chestAt(r, pos); c != nil {
			lead, _ := c.halves(r)
			lead.removeViewer(r, p)
			c.removeViewer(r, p)
			return
		}
		if _, loaded := r.Block(pos, 0); loaded {
			return
		}
	}
	if dim == nil {
		return
	}
	dim.RunAt(mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)}, func(o *world.Region) { //nolint:gosec // chunk coordinates fit int32
		if c := p.s.chestAt(o, pos); c != nil {
			lead, _ := c.halves(o)
			lead.removeViewer(o, p)
			c.removeViewer(o, p)
		}
	})
}

// tickChest closes the player's chest window when the chest is gone or too far, as
// BDS checks its open container each tick.
func (p *Player) tickChest() {
	if p.window.inv == nil {
		return
	}
	// A menu has no block to be near.
	if p.window.menu != nil {
		p.tickMenu()
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	// Checked first, since only then may the cart be read: BDS measures to the middle of the
	// block a cart is in.
	// A horse window has no chest behind it: the mob holds its slots.
	gone := p.windowChest(r) == nil
	if p.window.horse != nil {
		gone = !p.horseLive(r)
	}
	if !gone {
		at := p.window.pos
		if m := p.window.cart; m != nil {
			at = world.BlockAt(m.entity.Position())
		}
		if o := p.window.horse; o != nil {
			at = world.BlockAt(o.entity.Position())
		}
		if b := p.window.boat; b != nil {
			at = world.BlockAt(b.entity.Position())
		}
		d := p.entity.Position().Sub(blockVec(at).Add(mgl32.Vec3{0.5, 0.5, 0.5}))
		gone = d.Dot(d) > chestViewRange*chestViewRange
	}
	if gone {
		p.leaveChest(r, true)
		p.flush()
	}
}

// windowLive reports whether the open window's slots are there to work on: a menu's, or its
// chest's, cart's or boat's in this region, or its horse's.
func (p *Player) windowLive(r *world.Region) bool {
	return p.window.menu != nil || p.windowChest(r) != nil || p.horseLive(r)
}

// loadChestWork copies the open container's items for a request to work on; the
// result stays nil with none open.
func (p *Player) loadChestWork() []ItemStack {
	st := &p.requests
	st.chest = st.chest[:0]
	if p.window.inv == nil {
		return nil
	}
	r := p.entity.Region()
	if r == nil || !p.windowLive(r) {
		return nil
	}
	inv := p.window.inv
	st.chest = append(st.chest, inv.parts[0]...)
	st.chest = append(st.chest, inv.parts[1]...)
	return st.chest
}

// commitChestWork writes back what a request did to the open container and shows the
// slots it changed to the others who have it open.
func (p *Player) commitChestWork() {
	work := p.inventory.open
	if len(work) == 0 {
		return
	}
	r := p.entity.Region()
	if r == nil || !p.windowLive(r) {
		return
	}
	inv := p.window.inv
	for i, s := range work {
		cur := inv.at(i)
		if cur == nil {
			break
		}
		if cur.Unchanged(s) {
			continue
		}
		if c := p.windowChest(r); c != nil && c.furnace != nil && i == furnaceResult && !cur.Empty() && (s.Empty() || cur.StacksWith(s) && s.Count < cur.Count) {
			c.resultTaken(r, p, *cur, int(cur.Count)-int(s.Count))
		}
		*cur = s
		inv.holder.inventoryChanged(i)
		for _, v := range inv.Viewers() {
			if v != p {
				inv.sendSlot(v, i, true)
			}
		}
	}
}

// Viewers returns the players with this chest open.
func (c *Chest) Viewers(r *world.Region) []*Player {
	lead, _ := c.halves(r)
	return slices.Clone(lead.viewers)
}

// CloseViewers closes the window of everyone with this chest open.
func (c *Chest) CloseViewers(r *world.Region) {
	lead, _ := c.halves(r)
	lead.closeViewers(r)
}
