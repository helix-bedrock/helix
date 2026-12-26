package container

import (
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/server/registry"
)

// hopperCooldownTag is the saved cooldown of a hopper.
const hopperCooldownTag = "TransferCooldown"

// Hopper is when a hopper moves items next, as BDS counts it. The zero value is one just set,
// which moves on its first tick. Runs: owner of its block.
type Hopper struct {
	// cooldown is how many more of its ticks it waits.
	cooldown int32
	// lastTick is the world tick it last ticked in.
	lastTick int64
}

// Due counts a tick of the hopper at world tick now and reports whether it moves items in it.
// A second tick at the same time counts for nothing.
func (h *Hopper) Due(now int64) bool {
	if h.lastTick >= now {
		return false
	}
	h.lastTick = now
	if h.cooldown--; h.cooldown > 0 {
		return false
	}
	h.cooldown = 0
	return true
}

// Wait makes it wait ticks after a move.
func (h *Hopper) Wait(ticks int32) { h.cooldown = ticks }

// WaitFirst makes a hopper given its first item by another one wait ticks, one more if it has
// not ticked yet at world tick now, so a chain does not outrun itself.
func (h *Hopper) WaitFirst(now int64, ticks int32) {
	h.cooldown = ticks
	if h.lastTick < now {
		h.cooldown++
	}
}

// WaitIfReady makes it wait ticks unless it waits already.
func (h *Hopper) WaitIfReady(ticks int32) {
	if h.cooldown <= 0 {
		h.cooldown = ticks
	}
}

// Load takes the cooldown out of a saved compound.
func (h *Hopper) Load(saved map[string]any) {
	h.cooldown, _ = saved[hopperCooldownTag].(int32)
	delete(saved, hopperCooldownTag)
}

// Save writes the cooldown.
func (h *Hopper) Save(m map[string]any) { m[hopperCooldownTag] = h.cooldown }

// HopperResult is what one move of a hopper did.
type HopperResult uint8

// What a hopper's move did.
const (
	// HopperIdle is a move of nothing.
	HopperIdle HopperResult = iota
	// HopperMoved is an item moved between containers.
	HopperMoved
	// HopperPickedUp is a stack taken from the ground.
	HopperPickedUp
)

// SlotsEmpty reports whether the slots hold nothing.
func SlotsEmpty(slots []item.Stack) bool {
	for i := range slots {
		if !slots[i].Empty() {
			return false
		}
	}
	return true
}

// SlotsFull reports whether every slot holds a full stack.
func SlotsFull(reg *registry.Registry, slots []item.Stack) bool {
	for i := range slots {
		if s := &slots[i]; s.Empty() || s.Count < s.MaxStack(reg) {
			return false
		}
	}
	return true
}
