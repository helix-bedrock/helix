package vanilla

import (
	"fmt"
	"strconv"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// /loot as BDS 1.26.70 has it: where the items go (a place, players, a container, slots) times
// where they come from (a loot table, a mob's death, a block's drops). One roll is shared by
// everyone it goes to. The source is checked before the target.

var lootSpec = command.Spec{
	Name: commandname.Loot, Permission: command.GameDirectors,
	Overloads: []command.Runnable{
		lootCommand[lootSpawn, lootTable]{}, lootCommand[lootSpawn, lootKill]{}, lootCommand[lootSpawn, lootMine]{},
		lootCommand[lootGive, lootTable]{}, lootCommand[lootGive, lootKill]{}, lootCommand[lootGive, lootMine]{},
		lootCommand[lootInsert, lootTable]{}, lootCommand[lootInsert, lootKill]{}, lootCommand[lootInsert, lootMine]{},
		lootCommand[lootEntityCount, lootTable]{}, lootCommand[lootEntity, lootTable]{},
		lootCommand[lootEntityCount, lootKill]{}, lootCommand[lootEntity, lootKill]{},
		lootCommand[lootEntityCount, lootMine]{}, lootCommand[lootEntity, lootMine]{},
		lootCommand[lootBlockCount, lootTable]{}, lootCommand[lootBlock, lootTable]{},
		lootCommand[lootBlockCount, lootKill]{}, lootCommand[lootBlock, lootKill]{},
		lootCommand[lootBlockCount, lootMine]{}, lootCommand[lootBlock, lootMine]{},
	},
}

// The answers /loot gives in more than one place.
const (
	keyLootSuccess    = messagekey.CommandsLootSuccess
	keyLootOutOfWorld = messagekey.CommandsGenericOutOfWorld
	keyLootNoTable    = messagekey.CommandsLootFailureEntityNoLootTable
)

// lootCommand is one form of /loot: a target and a source.
type lootCommand[T lootTo, S lootFrom] struct {
	Target T `cmd:",inline"`
	Source S `cmd:",inline"`
}

// lootTo is where the items go.
type lootTo interface {
	// check answers what is wrong before anything is rolled, false when something is.
	check(out *command.Output) bool
	// place is the block the items go to; false when they go to an entity.
	place(src command.Source) (cube.Pos, bool)
	// put hands the items over and answers.
	put(run *lootRun, items []player.ItemStack)
}

// lootFrom is where the items come from.
type lootFrom interface {
	// place is the block the items come from; false when they do not come from one.
	place(src command.Source) (cube.Pos, bool)
	// roll makes the items, false after answering why there are none to make.
	roll(run *lootRun) ([]player.ItemStack, bool)
}

// lootRun is one /loot running.
type lootRun struct {
	src command.Source
	out *command.Output
	h   *player.Host
	// s is the blocks the command may touch; reach is false when there are none.
	s     blockSpace
	reach bool
	// late is set for one that waited for another region: its targets may have moved on since.
	late bool
}

// loaded reports whether the block at pos can be read and changed. Its height does not matter.
func (run *lootRun) loaded(pos cube.Pos) bool { return run.reach && run.s.loaded(box{pos, pos}) }

// Run rolls the items, then hands them over.
func (c lootCommand[T, S]) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok || !c.Target.check(out) {
		return
	}
	pos, ok := c.Source.place(src)
	if !ok {
		pos, ok = c.Target.place(src)
	}
	if ok && player.RunAtBlock(src, out, pos, c.Run) {
		return
	}
	run := &lootRun{src: src, out: out, h: h}
	run.s, run.reach = spaceOf(src)
	if kill, ok := any(c.Source).(lootKill); ok && kill.elsewhere(src) {
		kill.rollThere(run, c.Target.put)
		return
	}
	if items, ok := c.Source.roll(run); ok {
		c.Target.put(run, items)
	}
}

// lootTool is the word for the item a block is mined or a mob is killed with: an item's name,
// or the runner's own mainhand or offhand. Any other word is no tool.
type lootTool string

// The words for the runner's own items.
const (
	lootMainhand lootTool = "mainhand"
	lootOffhand  lootTool = "offhand"
)

// Type is the list's name in BDS.
func (lootTool) Type() string { return commandenum.Tool }

// Dynamic lets any word through. BDS lists none: the argument's name says what to type.
func (lootTool) Dynamic() {}

// item is the tool, false after answering that nobody has a hand to look in.
func (t lootTool) item(run *lootRun) (player.ItemStack, bool) {
	slot := player.TargetMainhand
	switch t {
	case lootOffhand:
		slot = player.TargetOffhand
	case lootMainhand:
	default:
		it, _ := run.h.NewItem(string(t), 1, 0)
		return it, true
	}
	if c, ok := run.src.(*player.ContextSource); ok && c.Executor() != nil {
		return player.TargetEquipment(c.Executor(), slot), true
	}
	if p, ok := player.SourcePlayer(run.src); ok {
		return player.TargetEquipment(p, slot), true
	}
	run.out.Fail(messagekey.CommandsLootFailureMainhandOffhandOnNonEntity)
	return player.ItemStack{}, false
}

// lootTable is the source "loot <loot_table> [tool]".
type lootTable struct {
	Source    command.Literal            `cmd:"loot"`
	LootTable string                     `cmd:"loot_table"`
	Tool      command.Optional[lootTool] `cmd:"<tool>|mainhand|offhand"`
}

// place is none: a table is nowhere.
func (lootTable) place(command.Source) (cube.Pos, bool) { return cube.Pos{}, false }

// roll rolls the table.
func (c lootTable) roll(run *lootRun) ([]player.ItemStack, bool) {
	if _, ok := c.Tool.Value.item(run); !ok {
		return nil, false
	}
	items, ok := run.h.TableLoot(c.LootTable)
	if !ok {
		run.out.Fail(messagekey.CommandsLootFailureInvalidLootTable, "loot_tables/"+c.LootTable+".json")
	}
	return items, ok
}

// lootKill is the source "kill <entity> [tool]".
type lootKill struct {
	Source command.Literal `cmd:"kill"`
	Entity command.TargetsOrNone
	Tool   command.Optional[lootTool] `cmd:"<tool>|mainhand|offhand"`
}

// place is none: the entity is on the region the command runs on.
func (lootKill) place(command.Source) (cube.Pos, bool) { return cube.Pos{}, false }

// elsewhere reports whether the one entity is on another region, or in a released chunk.
func (c lootKill) elsewhere(src command.Source) bool {
	return len(c.Entity.List) == 1 && !player.OnSource(src, c.Entity.List[0])
}

// rollThere rolls what the entity would drop on its own region and hands it over back on the
// command's. It counts as a success at once; a player who ran it is told the lines then.
func (c lootKill) rollThere(run *lootRun, put func(run *lootRun, items []player.ItemStack)) {
	tool, ok := c.Tool.Value.item(run)
	if !ok {
		return
	}
	killer, _ := player.SourcePlayer(run.src)
	runLater(run.out, c.Entity.List[0], func(t command.Target) {
		items, ok := run.h.KillLoot(t, tool, killer)
		player.RunAtSource(run.src, func(src command.Source) {
			back := &lootRun{src: src, out: &command.Output{}, h: run.h, late: true}
			back.s, back.reach = spaceOf(src)
			if ok {
				put(back, items)
			} else {
				back.out.Fail(keyLootNoTable, "item")
			}
			tellLater(src, back.out)
		})
	})
}

// roll rolls what the one entity would drop.
func (c lootKill) roll(run *lootRun) ([]player.ItemStack, bool) {
	tool, ok := c.Tool.Value.item(run)
	if !ok {
		return nil, false
	}
	switch len(c.Entity.List) {
	case 0:
		run.out.Fail(command.KeyNoTarget)
		return nil, false
	case 1:
	default:
		run.out.Fail(messagekey.CommandsGenericTooManyTargets)
		return nil, false
	}
	killer, _ := player.SourcePlayer(run.src)
	items, ok := run.h.KillLoot(c.Entity.List[0], tool, killer)
	if !ok {
		run.out.Fail(keyLootNoTable, "item")
	}
	return items, ok
}

// lootMine is the source "mine <TargetBlockPosition> [tool]".
type lootMine struct {
	Source   command.Literal            `cmd:"mine"`
	Position command.Position           `cmd:"TargetBlockPosition"`
	Tool     command.Optional[lootTool] `cmd:"<tool>|mainhand|offhand"`
}

// place is the block.
func (c lootMine) place(src command.Source) (cube.Pos, bool) {
	return world.BlockAt(c.Position.Resolve(src)), true
}

// roll is what the block drops; it stays where it is.
func (c lootMine) roll(run *lootRun) ([]player.ItemStack, bool) {
	tool, ok := c.Tool.Value.item(run)
	if !ok {
		return nil, false
	}
	pos, _ := c.place(run.src)
	if !run.loaded(pos) {
		run.out.Fail(keyLootOutOfWorld)
		return nil, false
	}
	return run.h.MineLoot(run.s.r, pos, tool), true
}

// lootSpawn is the target "spawn <position>".
type lootSpawn struct {
	Target   command.Literal `cmd:"spawn"`
	Position command.Position
}

// check has nothing to look at.
func (lootSpawn) check(*command.Output) bool { return true }

// place is the block the items appear in.
func (c lootSpawn) place(src command.Source) (cube.Pos, bool) {
	return world.BlockAt(c.Position.Resolve(src)), true
}

// put drops the items there.
func (c lootSpawn) put(run *lootRun, items []player.ItemStack) {
	at := c.Position.Resolve(run.src)
	if !run.loaded(world.BlockAt(at)) {
		run.out.Fail(keyLootOutOfWorld)
		return
	}
	for _, it := range items {
		run.h.ThrowItem(run.s.r, at, it)
	}
	run.out.Success(keyLootSuccess, strconv.Itoa(len(items)))
}

// lootGive is the target "give <players>".
type lootGive struct {
	Target  command.Literal `cmd:"give"`
	Players command.TargetsOrNone
}

// check has nothing to look at.
func (lootGive) check(*command.Output) bool { return true }

// place is none: players are served on their own regions.
func (lootGive) place(command.Source) (cube.Pos, bool) { return cube.Pos{}, false }

// put gives every player all the items and drops what does not fit; all of them count.
func (c lootGive) put(run *lootRun, items []player.ItemStack) {
	if len(c.Players.List) == 0 {
		run.out.Fail(command.KeyNoTarget)
		return
	}
	list, ok := onlyPlayers(run.out, c.Players.List)
	if !ok {
		return
	}
	for _, p := range list {
		p.Run(func(p *player.Player) {
			for _, it := range items {
				if rest := p.Give(it); !rest.Empty() {
					p.Drop(rest)
				}
			}
		})
	}
	run.out.Success(keyLootSuccess, strconv.Itoa(len(items)*len(list)))
}

// lootInsert is the target "insert <position>".
type lootInsert struct {
	Target   command.Literal `cmd:"insert"`
	Position command.Position
}

// check has nothing to look at.
func (lootInsert) check(*command.Output) bool { return true }

// place is the container.
func (c lootInsert) place(src command.Source) (cube.Pos, bool) {
	return world.BlockAt(c.Position.Resolve(src)), true
}

// put adds the items to the container, counting the stacks that went in.
func (c lootInsert) put(run *lootRun, items []player.ItemStack) {
	pos, _ := c.place(run.src)
	slots, ok := run.container(pos)
	if !ok {
		return
	}
	n := 0
	for _, it := range items {
		if rest := slots.Add(run.h, it); rest.Empty() {
			n++
		}
	}
	run.out.Success(keyLootSuccess, strconv.Itoa(n))
}

// container is the slots of the container at pos, false after answering that there is none.
func (run *lootRun) container(pos cube.Pos) (player.BlockSlots, bool) {
	if !run.loaded(pos) {
		run.out.Fail(keyLootOutOfWorld)
		return player.BlockSlots{}, false
	}
	slots, ok := run.h.SlotsAt(run.s.r, pos)
	if !ok {
		run.out.Fail(messagekey.CommandsLootFailureNoContainer, fmt.Sprintf("Pos(%d,%d,%d)", pos[0], pos[1], pos[2]))
	}
	return slots, ok
}

// checkLootCount answers a count under 0.
func checkLootCount(out *command.Output, count int32) bool {
	if count < 0 {
		out.Fail(messagekey.CommandsLootFailureNegativeCount)
		return false
	}
	return true
}

// lootBlock is the target "replace block <position> <slotType> <slotId>".
type lootBlock struct {
	Target   command.Literal `cmd:"replace"`
	Block    command.Literal `cmd:"block"`
	Position command.Position
	SlotType blockSlotType
	SlotID   int32 `cmd:"slotId"`
}

// lootBlockCount is lootBlock with a count of slots.
type lootBlockCount struct {
	To    lootBlock `cmd:",inline"`
	Count int32
}

// check has nothing to look at.
func (lootBlock) check(*command.Output) bool { return true }

// check refuses a count under 0.
func (c lootBlockCount) check(out *command.Output) bool { return checkLootCount(out, c.Count) }

// place is the container.
func (c lootBlock) place(src command.Source) (cube.Pos, bool) {
	return world.BlockAt(c.Position.Resolve(src)), true
}

// place is the container.
func (c lootBlockCount) place(src command.Source) (cube.Pos, bool) { return c.To.place(src) }

// put fills the slots from the one named to the last.
func (c lootBlock) put(run *lootRun, items []player.ItemStack) { c.replace(run, items, -1) }

// put fills as many slots as asked for.
func (c lootBlockCount) put(run *lootRun, items []player.ItemStack) {
	c.To.replace(run, items, int(c.Count))
}

// replace fills count slots from the one named, or all of them for a count of -1.
func (c lootBlock) replace(run *lootRun, items []player.ItemStack, count int) {
	pos, _ := c.place(run.src)
	slots, ok := run.container(pos)
	if !ok {
		return
	}
	size, first := slots.Size(), int(c.SlotID)
	id := strconv.Itoa(first)
	switch {
	case first < 0 || first >= size:
		run.out.Fail(messagekey.CommandsLootFailureInvalidSlotIdForSlotType, id, "0", strconv.Itoa(size-1), "none")
		return
	case count > size-first:
		run.out.Fail(messagekey.CommandsLootFailureCountExceedsContainerSize, strconv.Itoa(size))
		return
	case count < 0:
		count = size - first
	}
	items = items[:min(len(items), count)]
	if len(items) == 0 {
		run.out.Success(keyLootSuccess, "0")
		return
	}
	total := 0
	for i, it := range items {
		slots.SetItem(first+i, it)
		total += int(it.Count)
	}
	run.out.Success(messagekey.CommandsLootReplaceSuccessBlock, string(c.SlotType), id, strconv.Itoa(total), strconv.Itoa(len(items)))
}

// lootEntity is the target "replace entity <entity> <slotType> <slotId>".
type lootEntity struct {
	Target   command.Literal `cmd:"replace"`
	Kind     command.Literal `cmd:"entity"`
	Entity   command.TargetsOrNone
	SlotType entitySlotType
	SlotID   int32 `cmd:"slotId"`
}

// lootEntityCount is lootEntity with a count of slots.
type lootEntityCount struct {
	To    lootEntity `cmd:",inline"`
	Count int32
}

// check has nothing to look at.
func (lootEntity) check(*command.Output) bool { return true }

// check refuses a count under 0.
func (c lootEntityCount) check(out *command.Output) bool { return checkLootCount(out, c.Count) }

// place is none: entities are served on their own regions.
func (lootEntity) place(command.Source) (cube.Pos, bool) { return cube.Pos{}, false }

// place is none, as for lootEntity.
func (lootEntityCount) place(command.Source) (cube.Pos, bool) { return cube.Pos{}, false }

// put fills the slots from the one named to the last of its kind.
func (c lootEntity) put(run *lootRun, items []player.ItemStack) { c.replace(run, items, -1) }

// put fills as many slots as asked for.
func (c lootEntityCount) put(run *lootRun, items []player.ItemStack) {
	c.To.replace(run, items, int(c.Count))
}

// replace gives every target the items in its slots, a line for each, up to the first that
// cannot take them. One on another region is served on its own next tick, and a player who
// ran the command is told of it then.
func (c lootEntity) replace(run *lootRun, items []player.ItemStack, count int) {
	if len(c.Entity.List) == 0 {
		run.out.Fail(command.KeyNoTarget)
		return
	}
	runner, isPlayer := player.SourcePlayer(run.src)
	for _, t := range c.Entity.List {
		if !run.late && player.OnSource(run.src, t) {
			key, params, ok := c.fill(run.h, t, items, count)
			if !ok {
				run.out.Fail(key, params...)
				return
			}
			run.out.Success(key, params...)
			continue
		}
		runLater(run.out, t, func(t command.Target) {
			key, params, ok := c.fill(run.h, t, items, count)
			if isPlayer && (!ok || run.h.GameRules().SendCommandFeedback) {
				runner.Run(func(r *player.Player) { r.MessageTranslated(key, params...) })
			}
		})
	}
}

// lootChain is the equipment slots a hand's items go on to when there are more of them.
var lootChain = []player.TargetSlot{player.TargetMainhand, player.TargetOffhand, player.TargetHead}

// fill gives one target the items and returns the line about it; ok is false for one that says
// why they cannot go there. count is how many slots at most, -1 for the kind's own number.
// Runs: the target's region.
func (c lootEntity) fill(h *player.Host, t command.Target, items []player.ItemStack, count int) (key string, params []string, ok bool) {
	word, id := string(c.SlotType), strconv.Itoa(int(c.SlotID))
	var most int
	var set func(i int, it player.ItemStack) bool
	if s, worn := equipmentSlots[c.SlotType]; worn {
		chain := []player.TargetSlot{s}
		for i, first := range lootChain {
			if first == s {
				chain = lootChain[i:]
			}
		}
		most = len(chain)
		if count == 0 {
			most = 0
		}
		set = func(i int, it player.ItemStack) bool {
			if on, wears := h.WornSlot(it); s > player.TargetHead && s <= player.TargetFeet && (!wears || on != s) {
				return false
			}
			player.SetTargetEquipment(t, chain[i], it)
			return true
		}
	} else {
		var inv *player.Inventory
		var first int
		inv, first, most, key, params = c.storage(t, count)
		if key != "" {
			return key, params, false
		}
		set = func(i int, it player.ItemStack) bool { return inv.SetItem(first+i, it) }
	}
	items = items[:min(len(items), most)]
	if len(items) == 0 {
		return keyLootSuccess, []string{"0"}, true
	}
	total, slots := 0, 0
	for i, it := range items {
		if set(i, it) {
			total += int(it.Count)
			slots++
		}
	}
	return messagekey.CommandsLootReplaceSuccess, []string{word, id, t.Name(), strconv.Itoa(total), strconv.Itoa(slots)}, true
}

// storage is the inventory a slot type names, its first slot for the items and how many it may
// take from there, or the line that says why it cannot. Without a count the hotbar runs on into
// the inventory, and the inventory stops a hotbar's length early but takes one slot at least.
// Runs: the target's region.
func (c lootEntity) storage(t command.Target, count int) (inv *player.Inventory, first, most int, key string, params []string) {
	word, slot := string(c.SlotType), int(c.SlotID)
	if c.SlotType == commandword.SlotEquippable {
		return nil, 0, 0, command.KeyException, nil
	}
	refused := func() (*player.Inventory, int, int, string, []string) {
		return nil, 0, 0, messagekey.CommandsLootFailureInvalidSlotTypeForEntity, []string{t.Name(), word}
	}
	p, ok := t.(*player.Player)
	if !ok {
		return refused()
	}
	inv = p.Inventory()
	all, store := inv.Size(), inv.Size()-hotbarSize
	var size int
	switch c.SlotType {
	case slotHotbar:
		size, first, most = hotbarSize, slot, all-slot
	case slotInventory:
		size, first, most = store, hotbarSize+slot, max(1, store-hotbarSize-slot)
	case slotEnderChest:
		inv = p.EnderChest()
		all = inv.Size()
		size, first, most = all, slot, all-slot
	default:
		return refused()
	}
	tooMany := func(n int) (*player.Inventory, int, int, string, []string) {
		return nil, 0, 0, messagekey.CommandsLootFailureCountExceedsContainerSize, []string{strconv.Itoa(n)}
	}
	switch {
	case slot < 0 || slot >= size:
		return nil, 0, 0, messagekey.CommandsLootFailureInvalidSlotIdForSlotType, []string{strconv.Itoa(slot), "0", strconv.Itoa(size - 1), word}
	case count < 0:
		return inv, first, most, "", nil
	case first+count > all:
		if c.SlotType == slotHotbar {
			return tooMany(all)
		}
		return tooMany(size)
	case count > store:
		return tooMany(store)
	}
	return inv, first, count, "", nil
}
