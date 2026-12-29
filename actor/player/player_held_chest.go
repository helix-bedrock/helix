package player

import (
	"encoding/hex"
	"maps"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// A shulker box placed from an item whose contents are stored (item.Contents) does not read
// them: it goes cold at once, keeping each slot's count from the contents as shown, and
// reads them only when something uses them (opened, a hopper, a comparator needs no read).
// Broken before that, it gives its item the same stored contents, so a box carried, placed
// and picked up again never reads them at all. Helix's own rule, beyond BDS.

// holdFrom makes the box cold on stored contents h.
func (c *Chest) holdFrom(h *item.Contents) {
	c.items = [chestSize]ItemStack{}
	c.coldSlots = [chestSize]coldSlot{}
	if shown, ok := item.ShownItems(h); ok {
		for _, saved := range item.Compounds(shown) {
			if slot, isSlot := saved[nbtkey.Slot].(uint8); isSlot && int(slot) < chestSize {
				c.coldSlots[slot] = c.coldSlotOf(item.FromNBT(saved))
			}
		}
	}
	c.boxHeld, c.cold, c.idle = h, true, 0
	c.coldGen++
}

// warmFromHeld reads the items of a box cold on stored contents, reporting whether it was
// one. On a read error the box stays cold, so its saves keep the reference.
func (c *Chest) warmFromHeld() bool {
	h := c.boxHeld
	if h == nil {
		return false
	}
	list, ok := c.s.held.List(h)
	if !ok {
		sum := h.Record()
		c.s.log.Error("read item contents", "record", hex.EncodeToString(sum[:8]))
		return true
	}
	for _, item := range item.Compounds(list) {
		if slot, ok := item[nbtkey.Slot].(uint8); ok && int(slot) < chestSize {
			c.items[slot] = c.s.loadedItem(item)
		}
	}
	c.boxHeld, c.cold, c.idle, c.coldSlots = nil, false, 0, [chestSize]coldSlot{}
	return true
}

// heldSaveData is SaveData of a box cold on stored contents: the reference in place of the
// items.
func (c *Chest) heldSaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(c.saved)
	if m == nil {
		m = map[string]any{}
	}
	maps.Copy(m, c.NetworkData(pos))
	if key, v := c.boxHeld.Saved(); key != "" {
		m[key] = v
	}
	m[nbtkey.Findable] = nbtnum.Bool(c.findable)
	return m
}

// dropsHeld gives the box items dropped what a box cold on stored contents holds, unread,
// and its name.
func (c *Chest) dropsHeld(items []ItemStack) []ItemStack {
	name, _ := c.saved[nbtkey.CustomName].(string)
	for i := range items {
		if !item.ShulkerBox(items[i].Name) {
			continue
		}
		items[i] = items[i].WithTag(nbtkey.Items, c.boxHeld)
		if name != "" {
			items[i] = items[i].WithTag(nbtkey.Display, map[string]any{nbtkey.Name: name})
		}
	}
	return items
}
