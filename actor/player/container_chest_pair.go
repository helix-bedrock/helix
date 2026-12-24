package player

import (
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// doubleHolder holds both halves of a double chest's slots.
type doubleHolder struct{ lead, follower *Chest }

func (h doubleHolder) inventoryViewers() []*Player { return h.lead.viewers }

func (h doubleHolder) inventoryChanged(slot int) {
	if slot < chestSize {
		h.lead.chunk.Changed()
		return
	}
	h.follower.chunk.Changed()
}

// BlockEntityPlaced tries the two neighbours a chest facing this way can pair with.
func (c *Chest) BlockEntityPlaced(r *world.Region, pos cube.Pos) {
	c.pos = pos
	if c.ender || c.shulker || c.machine != nil {
		return
	}
	block, ok := r.Block(pos, 0)
	if !ok {
		return
	}
	// BDS tries the two neighbours beside the way the chest faces, in this order.
	for _, side := range c.s.chests.dir[block].Beside() {
		c.tryPair(r, pos.Side(side))
	}
}

// tryPair pairs with the chest at pos if it can: this chest follows, the one that
// was there leads. Anyone who has that chest open is closed out.
func (c *Chest) tryPair(r *world.Region, pos cube.Pos) {
	if c.paired {
		return
	}
	o := c.s.chestAt(r, pos)
	if o == nil || !c.canPair(r, o) {
		return
	}
	if g := c.s.game; g.chestPairEv.Has() {
		e := ChestPairEvent{Region: r, Chest: c, Other: o}
		g.chestPairEv.fire(&e)
		if e.Cancelled() {
			return
		}
	}
	o.closeViewers(r)
	c.link(o.pos, false)
	o.link(c.pos, true)
}

// canPair is BDS's rule for two chests: the other has no partner, is on the same
// level, of the same kind, faces the same way and stands beside this one rather
// than in front of it. It must also be the block right next to it: a pair loaded
// from saved data names its partner by position, and a far one would share one
// inventory across the world (the chest entanglement trick). Helix's own rule,
// beyond BDS; real pairs are always next to each other.
func (c *Chest) canPair(r *world.Region, o *Chest) bool {
	if o.paired || o.pos[1] != c.pos[1] {
		return false
	}
	if dx, dz := o.pos[0]-c.pos[0], o.pos[2]-c.pos[2]; dx*dx+dz*dz != 1 {
		return false
	}
	a, okA := r.Block(c.pos, 0)
	b, okB := r.Block(o.pos, 0)
	if !okA || !okB {
		return false
	}
	t := c.s.chests
	if t.kind[a] == chestNone || t.kind[a] == chestEnder || t.kind[a] != t.kind[b] || t.dir[a] != t.dir[b] {
		return false
	}
	alongX := t.dir[a].FacesZ()
	if o.pos[0] == c.pos[0] {
		return !alongX
	}
	return alongX
}

// link makes pos this chest's partner.
func (c *Chest) link(pos cube.Pos, lead bool) {
	c.paired, c.pending, c.unpaired, c.partner, c.lead = true, false, false, pos, lead
	c.changed = true
}

// forget drops the partner, as BDS keeps a chest that once had one.
func (c *Chest) forget() {
	c.paired, c.pending, c.lead, c.unpaired, c.changed = false, false, true, true, true
}

// unpair takes the two halves apart, closing out anyone with them open.
func (c *Chest) unpair(r *world.Region) {
	lead, _ := c.halves(r)
	lead.closeViewers(r)
	if o := c.mate(r); o != nil {
		o.forget()
	}
	c.forget()
}

// mate is the other half, if its chunk is here.
func (c *Chest) mate(r *world.Region) *Chest {
	if !c.paired {
		return nil
	}
	return c.s.chestAt(r, c.partner)
}

// halves returns the lead and the follower, nil if the chest is single.
func (c *Chest) halves(r *world.Region) (lead, follower *Chest) {
	o := c.mate(r)
	switch {
	case o == nil:
		return c, nil
	case c.lead:
		return c, o
	}
	return o, c
}

// tickPair links a pair loaded from the save once the partner's chunk is here, and
// drops a partner that is gone.
func (c *Chest) tickPair(r *world.Region) {
	switch {
	case c.pending:
		if _, loaded := r.Block(c.partner, 0); !loaded {
			return
		}
		c.pending = false
		if o := c.s.chestAt(r, c.partner); o != nil && c.canPair(r, o) {
			c.link(o.pos, true)
			o.link(c.pos, false)
		}
	case c.paired:
		if _, loaded := r.Block(c.partner, 0); !loaded {
			return
		}
		o := c.s.chestAt(r, c.partner)
		if o == nil {
			c.forget()
			return
		}
		if !o.paired || o.partner != c.pos {
			if c.canPair(r, o) {
				o.link(c.pos, !c.lead)
			} else {
				c.unpair(r)
			}
		}
	default:
		c.lead = true
	}
}

// ChestPairEvent is a placed chest about to pair with the one beside it. Cancel it to
// leave both single.
type ChestPairEvent struct {
	Cancellable
	Region *world.Region
	// Chest is the chest just placed, Other the one it would pair with.
	Chest, Other *Chest
}

// OnChestPair listens to placed chests about to pair.
func OnChestPair(s *Setup, fn func(e *ChestPairEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.chestPairEv, fn, p, opts...)
}

// Partner returns the other half's position, false if the chest is single.
func (c *Chest) Partner() (cube.Pos, bool) { return c.partner, c.paired }

// Lead reports whether this half holds the first slots of a double chest; a single
// chest is its own lead.
func (c *Chest) Lead() bool { return c.lead }

// reopenChest shows the window again, the player staying among the chest's viewers
// so the lid stays up and no close event fires.
func (p *Player) reopenChest(r *world.Region, c *Chest) {
	p.sendNow(&packet.ContainerClose{WindowID: p.window.id, ContainerType: p.window.closeType(), ServerSide: true})
	p.window.open = false
	p.openChest(r, c, p.window.pos)
}

// PairWith pairs this chest with other as its lead, closing their windows. BDS's rule
// must allow it: beside each other, same kind, same direction, other unpaired. False
// if it does not or this chest already has a partner.
func (c *Chest) PairWith(r *world.Region, other *Chest) bool {
	if c.paired || c == other || !c.canPair(r, other) {
		return false
	}
	c.closeViewers(r)
	other.closeViewers(r)
	c.link(other.pos, true)
	other.link(c.pos, false)
	return true
}

// Unpair splits a double chest into two single ones, closing their windows.
func (c *Chest) Unpair(r *world.Region) {
	if c.paired {
		c.unpair(r)
	}
}
