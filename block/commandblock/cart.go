package commandblock

import (
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/gamerule"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
)

// BDS's NBT keys only a command block minecart has.
const (
	keyTicking          = "Ticking"
	keyCurrentTickCount = "CurrentTickCount"
)

// cartTickDelay is the TickDelay of a new command block minecart, as its clients are told by BDS.
const cartTickDelay int32 = 3

// Cart is the command block in a minecart: it runs again and again while the cart stands on a powered
// activator rail, and has no mode, condition or chain. Runs: owner of the cart's region.
type Cart struct {
	Base
	// ticking is set while the cart is on a powered activator rail.
	ticking bool
	// count is how many ticks on the rail are left until the next run.
	count int32
}

// NewCart is the command block of a new minecart.
func NewCart() *Cart {
	return &Cart{Base: Base{TrackOutput: true, TickDelay: cartTickDelay, ExecuteOnFirstTick: true, Version: version}}
}

// LoadCart is the command block of a saved minecart, read from the entity's own keys.
func LoadCart(saved map[string]any) *Cart {
	c := NewCart()
	c.load(saved)
	c.ticking = flag(saved, keyTicking)
	c.count, _ = saved[keyCurrentTickCount].(int32)
	return c
}

// Save writes the command block's keys into the entity's.
func (c *Cart) Save(m map[string]any) {
	c.save(m)
	m[keyTicking] = nbtnum.Bool(c.ticking)
	m[keyCurrentTickCount] = c.count
}

// Edit takes over what the editor asks. A cart that is not running starts its wait anew: none with
// ExecuteOnFirstTick, else TickDelay.
func (c *Cart) Edit(e Edit) {
	c.edit(e)
	if c.ticking {
		return
	}
	c.count = c.TickDelay
	if c.ExecuteOnFirstTick {
		c.count = 0
	}
}

// Tick is a tick of the cart, powered while it stands on a powered activator rail: do runs the command
// under the name once every TickDelay+1 such ticks. Off the rail the wait stands still.
func (c *Cart) Tick(r *world.Region, powered bool, rules *gamerule.Rules, do func(name, text string) (uint32, command.Message)) {
	c.ticking = powered
	if !powered {
		return
	}
	if c.count > 0 {
		c.count--
		return
	}
	c.perform(r, rules, do)
	c.count = c.TickDelay
}

// Ticking reports whether the cart is on a powered activator rail.
func (c *Cart) Ticking() bool { return c.ticking }

// TakeChange reports whether something clients see changed since the last call.
func (c *Cart) TakeChange() bool {
	changed := c.dirty
	c.dirty = false
	return changed
}
