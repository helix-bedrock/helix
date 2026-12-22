package player

import (
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// What /loot rolls: a table, a mob's death and a block's drops, none of them doing anything to
// the mob or the block, and none of them asking the game rules that turn drops off.

// TableLoot rolls the loot table of a name as a command types it, such as
// "chests/simple_dungeon", whatever its case; false when there is none. Runs: anywhere.
func (h *Host) TableLoot(name string) ([]ItemStack, bool) {
	table := "loot_tables/" + strings.ToLower(name) + ".json"
	if h.entityLoot == nil || !h.entityLoot.Has(table) {
		return nil, false
	}
	return h.rollStacks(table, &loot.EntityContext{Random: lootRandom{}, Difficulty: h.Difficulty()}), true
}

// rollStacks rolls a table into items.
func (h *Host) rollStacks(table string, c *loot.EntityContext) []ItemStack {
	drops := h.entityLoot.Roll(table, c, nil)
	out := make([]ItemStack, 0, len(drops))
	for _, d := range drops {
		out = append(out, h.lootStacks(d)...)
	}
	return out
}

// KillLoot rolls what a command's target would drop if killer (nil for nobody) killed it with
// tool: nothing for one without loot. It reports false for a dropped item, which has no loot
// to ask for. Runs: the target's region.
func (h *Host) KillLoot(t command.Target, tool ItemStack, killer *Player) ([]ItemStack, bool) {
	e, ok := t.(EntityTarget)
	if ok && e.rest != nil {
		// What it would drop is not known without its chunk.
		return nil, e.entityType() != itemEntityID
	}
	if !ok {
		return nil, true
	}
	switch o := e.e.Owner().(type) {
	case *ItemActor:
		return nil, false
	case *Mob:
		r := e.e.Region()
		table := o.m.LootTable()
		if r == nil || table == "" || h.entityLoot == nil {
			return nil, true
		}
		c := o.lootContext(r)
		c.Looting, c.Tool = h.lootingOn(tool), h.lootTool(tool)
		if killer != nil {
			c.KillerPlayer, c.Killer, c.Damager = true, entityname.Player, entityname.Player
		}
		return h.rollStacks(table, c), true
	}
	return nil, true
}

// MineLoot is what the block at pos drops when broken with tool, without what it holds; nothing
// for a tool that does not harvest it. Runs: owner of the chunk.
func (h *Host) MineLoot(r *world.Region, pos cube.Pos, tool ItemStack) []ItemStack {
	b, ok := r.Block(pos, 0)
	if !ok {
		return nil
	}
	blocks := h.reg.Blocks
	info := BreakInfo{Pos: pos, Block: b, Name: blocks.Name(b), Item: tool, DestroyTime: blocks.Properties(b).DestroyTime}
	if !h.game.harvests(&info) {
		return nil
	}
	items, _ := h.game.sys.Drops(h, b, h.toolContext(r, pos, tool))
	return items
}

// ThrowItem drops a stack at a position with a new item's usual small jump. Runs: owner of the
// chunk.
func (h *Host) ThrowItem(r *world.Region, at mgl32.Vec3, it ItemStack) {
	h.spawnItemFor(r, it, at, mgl32.Vec3{dropDrift(), dropUp, dropDrift()}, blockDropDelay, 0)
}

// WornSlot is the armour slot an item is worn in; false for one that is not worn. Runs:
// anywhere.
func (h *Host) WornSlot(it ItemStack) (TargetSlot, bool) {
	t, ok := h.reg.Items.ByName(it.Name)
	if !ok || !t.Wearable {
		return 0, false
	}
	return TargetHead + TargetSlot(t.ArmorSlot), true
}
