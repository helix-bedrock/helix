package player

import (
	"maps"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// pickDataLore is the lore BDS puts on a block picked with its data.
const pickDataLore = "(+DATA)"

// pickDataDropped are the keys BDS leaves out of a block entity saved onto an item: where
// it is and what it is, which the placed block gives anew.
var pickDataDropped = [...]string{"id", "x", "y", "z", "isMovable"}

// itemOnlyTags are an item's own tags, never a block entity's, so a block item holding
// only these carries no block data.
var itemOnlyTags = map[string]bool{
	"display": true, "RepairCost": true, "ench": true, "minecraft:item_lock": true,
	"minecraft:keep_on_death": true, "CanPlaceOn": true, "CanDestroy": true, "Damage": true,
}

// withBlockData is a stack picked with the data of the block entity at pos, as BDS: the
// entity's save without its place and kind (a chest's partner and a bed's colour too)
// becomes the item's whole tag, with "(+DATA)" as its lore. A container's items come along;
// the client gets them as it gets a shulker box's (networkTag). Only creative players can
// get such an item: the pick makes a new one only for them. Runs: owner of the chunk of pos.
func withBlockData(r *world.Region, pos cube.Pos, s ItemStack) ItemStack {
	be, ok := r.BlockEntity(pos)
	if !ok {
		return s
	}
	tag := maps.Clone(be.SaveData(pos))
	for _, k := range pickDataDropped {
		delete(tag, k)
	}
	switch be.(type) {
	case *Chest:
		delete(tag, "pairx")
		delete(tag, "pairz")
	case *bedEntity:
		delete(tag, bedColorTag)
	}
	if len(tag) == 0 {
		return s
	}
	tag["display"] = map[string]any{"Lore": []any{pickDataLore}}
	s.Tag = tag
	return s
}

// blockDataOf is the block entity data a block item carries: its tag without the item's own
// tags, with any "BlockEntityTag" compound merged over it, as BDS reads a placed item. Nil
// when it carries none.
func blockDataOf(tag map[string]any) map[string]any {
	var data map[string]any
	for k, v := range tag {
		if itemOnlyTags[k] || k == "BlockEntityTag" {
			continue
		}
		if data == nil {
			data = map[string]any{}
		}
		data[k] = v
	}
	if extra, ok := tag["BlockEntityTag"].(map[string]any); ok && len(extra) > 0 {
		if data == nil {
			data = map[string]any{}
		}
		maps.Copy(data, extra)
	}
	return data
}

// placeBlockData gives the block entity a block item made the data the item carries, as
// BDS loads a placed item's tag into its block entity. A container takes the items and,
// for a named item, the name; any other block entity is loaded again from its new save with
// the data over it, so it keeps its place and kind. Shulker boxes and decorated pots take
// theirs elsewhere. Runs: owner of the chunk of the placement.
func (s *Host) placeBlockData(r *world.Region, pl *Placement) {
	data := blockDataOf(pl.Item.Tag)
	if data == nil {
		return
	}
	be, ok := r.BlockEntity(pl.Pos)
	if !ok {
		return
	}
	if c, ok := be.(*Chest); ok {
		c.Warm(pl.Pos)
		for _, item := range compounds(data[shulkerItemsTag]) {
			if slot, ok := item["Slot"].(uint8); ok && int(slot) < len(c.items) {
				c.items[slot] = s.loadedItem(item)
			}
		}
		if name, ok := data["CustomName"].(string); ok {
			if c.saved == nil {
				c.saved = map[string]any{}
			}
			c.saved["CustomName"] = name
		}
		c.changed = true
		r.SaveBlockEntity(pl.Pos)
		return
	}
	base := be.SaveData(pl.Pos)
	saved := maps.Clone(base)
	maps.Copy(saved, data)
	for _, k := range pickDataDropped {
		if v, ok := base[k]; ok {
			saved[k] = v
		} else {
			delete(saved, k)
		}
	}
	fresh, ok := chestEntities{s: s}.Load(pl.Pos, saved)
	if !ok || fresh == nil {
		return
	}
	r.SetBlockEntity(pl.Pos, fresh)
	if placed, ok := fresh.(world.BlockEntityPlacer); ok {
		placed.BlockEntityPlaced(r, pl.Pos)
	}
}
