package vanilla

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/world/cube"
)

// /replaceitem as BDS 1.26.70 has it.

var replaceItemSpec = command.Spec{
	Name: commandname.Replaceitem, Permission: command.GameDirectors,
	Overloads: []command.Runnable{replaceBlockItem{}, replaceEntityItem{}, replaceBlockItemMode{}, replaceEntityItemMode{}},
}

// replaceMax is the most items one slot is given, whatever the item's own stack size.
const replaceMax = 64

// blockSlotType is the word for a block's slots.
type blockSlotType string

// Type is the enum's name in BDS.
func (blockSlotType) Type() string { return commandenum.BlockEquipmentSlot }

// The words for the slots only a player has.
const (
	slotHotbar     = commandword.SlotHotbar
	slotInventory  = commandword.SlotInventory
	slotEnderChest = commandword.SlotEnderchest
)

// hotbarSize is how many slots the hotbar has; the rest of the inventory follows it.
const hotbarSize = 9

// equipmentSlots are the slots every entity has, whatever slot number comes with them.
var equipmentSlots = map[entitySlotType]player.TargetSlot{
	"slot.weapon.mainhand": player.TargetMainhand, "slot.weapon.offhand": player.TargetOffhand,
	"slot.armor.head": player.TargetHead, "slot.armor.chest": player.TargetChest,
	"slot.armor.legs": player.TargetLegs, "slot.armor.feet": player.TargetFeet,
	"slot.armor.body": player.TargetBody,
}

// entitySlotType is the word for a kind of slot an entity has. BDS lists slot.equippable too, but takes it for
// no entity.
type entitySlotType string

// Type is the enum's name in BDS.
func (entitySlotType) Type() string { return commandenum.EntityEquipmentSlot }

// replaceMode is what happens to an item already in the slot.
type replaceMode string

// replaceKeep leaves a slot that holds something alone.
const replaceKeep replaceMode = commandword.Keep

// Type is the enum's name in BDS.
func (replaceMode) Type() string { return commandenum.ReplaceMode }

// replaceBlockItem is /replaceitem block <position> <slotType> <slotId> <itemName> [amount]
// [data] [components].
type replaceBlockItem struct {
	Block      command.Literal `cmd:"block"`
	Position   command.BlockPosition
	SlotType   blockSlotType
	SlotID     int32 `cmd:"slotId"`
	ItemName   command.Item
	Amount     command.Optional[int32]
	Data       command.Optional[int32]
	Components command.Optional[command.JSON]
}

// replaceEntityItem is /replaceitem entity <target> <slotType> <slotId> <itemName> [amount]
// [data] [components].
type replaceEntityItem struct {
	Entity     command.Literal `cmd:"entity"`
	Target     command.Targets
	SlotType   entitySlotType
	SlotID     int32 `cmd:"slotId"`
	ItemName   command.Item
	Amount     command.Optional[int32]
	Data       command.Optional[int32]
	Components command.Optional[command.JSON]
}

// replaceBlockItemMode is replaceBlockItem with <destroy|keep> ahead of the item.
type replaceBlockItemMode struct {
	Block           command.Literal `cmd:"block"`
	Position        command.BlockPosition
	SlotType        blockSlotType
	SlotID          int32 `cmd:"slotId"`
	OldItemHandling replaceMode
	ItemName        command.Item
	Amount          command.Optional[int32]
	Data            command.Optional[int32]
	Components      command.Optional[command.JSON]
}

// replaceEntityItemMode is replaceEntityItem with <destroy|keep> ahead of the item.
type replaceEntityItemMode struct {
	Entity          command.Literal `cmd:"entity"`
	Target          command.Targets
	SlotType        entitySlotType
	SlotID          int32 `cmd:"slotId"`
	OldItemHandling replaceMode
	ItemName        command.Item
	Amount          command.Optional[int32]
	Data            command.Optional[int32]
	Components      command.Optional[command.JSON]
}

// Run puts the item in the block's slot.
func (c replaceBlockItem) Run(src command.Source, out *command.Output) {
	w := replacement{slot: c.SlotID, name: c.ItemName, amount: c.Amount, data: c.Data, components: c.Components}
	w.inBlock(src, out, c.Position, string(c.SlotType))
}

// Run puts the item in the block's slot, unless it is to keep what is there.
func (c replaceBlockItemMode) Run(src command.Source, out *command.Output) {
	w := replacement{slot: c.SlotID, keep: c.OldItemHandling == replaceKeep, name: c.ItemName, amount: c.Amount, data: c.Data, components: c.Components}
	w.inBlock(src, out, c.Position, string(c.SlotType))
}

// Run puts the item in every target's slot.
func (c replaceEntityItem) Run(src command.Source, out *command.Output) {
	w := replacement{slot: c.SlotID, name: c.ItemName, amount: c.Amount, data: c.Data, components: c.Components}
	w.onTargets(src, out, c.Target.List, c.SlotType)
}

// Run puts the item in every target's slot, unless it is to keep what is there.
func (c replaceEntityItemMode) Run(src command.Source, out *command.Output) {
	w := replacement{slot: c.SlotID, keep: c.OldItemHandling == replaceKeep, name: c.ItemName, amount: c.Amount, data: c.Data, components: c.Components}
	w.onTargets(src, out, c.Target.List, c.SlotType)
}

// replacement is what every form of /replaceitem puts where.
type replacement struct {
	slot       int32
	keep       bool
	name       command.Item
	amount     command.Optional[int32]
	data       command.Optional[int32]
	components command.Optional[command.JSON]
}

// count is how many items were asked for, 1 by default.
func (w replacement) count() int32 {
	if w.amount.Set {
		return w.amount.Value
	}
	return 1
}

// item builds the item, answering why it could not. Air is the empty item. Data that is no
// item's value is taken as 0.
func (w replacement) item(h *player.Host, out *command.Output) (player.ItemStack, bool) {
	data := w.data.Value
	if data < 0 || data > math.MaxInt16 {
		data = 0
	}
	it := player.ItemStack{}
	if identifier.Full(string(w.name)) != blockname.Air {
		var ok bool
		if it, ok = h.CommandItem(string(w.name), 1, int16(data)); !ok {
			out.Fail(messagekey.CommandsGiveItemNotFound, string(w.name))
			return it, false
		}
		if w.components.Set {
			var msg string
			if it, msg, ok = applyComponents(h, it, string(w.components.Value)); !ok {
				componentFailed(out, msg)
				return it, false
			}
		}
	}
	if !inRange(out, w.count(), 1, replaceMax) {
		return it, false
	}
	if !it.Empty() {
		// More than a stack holds is cut to a full stack; the answer still names what was asked for.
		it.Count = min(uint8(w.count()), it.MaxStack(h.Registry())) //nolint:gosec // at most replaceMax
	}
	return it, true
}

// airShown is what the answers call the empty item.
const airShown = "Air"

// shown is the item's part of an answer: how many and its name.
func (w replacement) shown(it player.ItemStack) []string {
	name := airShown
	if !it.Empty() {
		name = player.ItemShownName(it)
	}
	return []string{strconv.Itoa(int(w.count())), name}
}

// inBlock puts the item in a slot of the container at a position.
func (w replacement) inBlock(src command.Source, out *command.Output, at command.BlockPosition, word string) {
	pos := cube.Pos(at.Resolve(src))
	if player.RunAtBlock(src, out, pos, func(src command.Source, out *command.Output) { w.inBlock(src, out, at, word) }) {
		return
	}
	var slots player.BlockSlots
	s, ok := spaceOf(src)
	if ok {
		slots, ok = s.h.SlotsAt(s.r, pos)
	}
	if !ok {
		out.Fail(messagekey.CommandsReplaceitemNoContainer, fmt.Sprintf("Pos(%d,%d,%d)", pos[0], pos[1], pos[2]))
		return
	}
	it, ok := w.item(s.h, out)
	if !ok {
		return
	}
	slot := strconv.Itoa(int(w.slot))
	switch {
	case w.slot < 0 || int(w.slot) >= slots.Size():
		out.Fail(messagekey.CommandsReplaceitemBadSlotNumber, slot, "0", strconv.Itoa(slots.Size()-1))
	case w.keep && !slots.Item(int(w.slot)).Empty():
		out.Fail(messagekey.CommandsReplaceitemFailed, append([]string{commandword.None, slot}, w.shown(it)...)...)
	default:
		slots.SetItem(int(w.slot), it)
		out.Success(messagekey.CommandsReplaceitemSuccess, append([]string{word, slot}, w.shown(it)...)...)
	}
}

// onTargets puts the item in a slot of every target: a line for each it failed on, then one
// naming the others. A player on another region is served on its own next tick, and a player who
// ran the command is told of it then.
func (w replacement) onTargets(src command.Source, out *command.Output, targets []command.Target, word entitySlotType) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	it, ok := w.item(h, out)
	if !ok {
		return
	}
	runner, isPlayer := player.SourceReader(src)
	var done []string
	for _, t := range targets {
		if player.OnSource(src, t) {
			if key, params := w.on(t, word, it); key != "" {
				out.Fail(key, params...)
				continue
			}
			done = append(done, t.Name())
			continue
		}
		runLater(out, t, func(t command.Target) {
			key, params := w.on(t, word, it)
			if !isPlayer {
				return
			}
			if key == "" && runner.Host().GameRules().SendCommandFeedback {
				key, params = messagekey.CommandsReplaceitemSuccessEntity, w.success(word, []string{t.Name()}, it)
			}
			if key != "" {
				runner.Run(func(r *player.Player) { r.MessageTranslated(key, params...) })
			}
		})
	}
	if len(done) == 0 {
		return
	}
	out.Success(messagekey.CommandsReplaceitemSuccessEntity, w.success(word, done, it)...)
	for range len(done) - 1 {
		out.Succeed()
	}
}

// success is the parameters of the line naming the targets that got the item.
func (w replacement) success(word entitySlotType, names []string, it player.ItemStack) []string {
	return append([]string{string(word), strconv.Itoa(int(w.slot)), strings.Join(names, ", ")}, w.shown(it)...)
}

// on puts the item in one target's slot, giving the line that says why not, or no key. An
// equipment slot takes any slot number and any entity has it. Runs: the target's region.
func (w replacement) on(t command.Target, word entitySlotType, it player.ItemStack) (key string, params []string) {
	slot := strconv.Itoa(int(w.slot))
	failed := append([]string{string(word), slot}, w.shown(it)...)
	if s, ok := equipmentSlots[word]; ok {
		if w.keep && !player.TargetEquipment(t, s).Empty() {
			return messagekey.CommandsReplaceitemFailed, failed
		}
		player.SetTargetEquipment(t, s, it)
		return "", nil
	}
	if e, ok := t.(player.EntityTarget); ok {
		if s, ok := e.MobSlots(string(word)); ok {
			return w.onMob(e, s, it, failed)
		}
	}
	var inv *player.Inventory
	first, size := 0, 0
	p, isPlayer := t.(*player.Player)
	if e, ok := t.(player.EntityTarget); ok && word == slotInventory {
		if c := e.VehicleChest(); c != nil {
			inv = c.Inventory(e.Entity().Region())
			size = inv.Size()
		}
	}
	switch {
	case inv != nil:
	case !isPlayer:
		return command.KeyException, nil
	case word == slotHotbar:
		inv, size = p.Inventory(), hotbarSize
	case word == slotInventory:
		inv, first = p.Inventory(), hotbarSize
		size = inv.Size() - first
	case word == slotEnderChest:
		inv = p.EnderChest()
		size = inv.Size()
	default:
		return command.KeyException, nil
	}
	at := first + int(w.slot)
	switch {
	case w.slot < 0 || int(w.slot) >= size:
		return messagekey.CommandsReplaceitemBadSlotNumber, []string{slot, "0", strconv.Itoa(size - 1)}
	case w.keep && !inv.Item(at).Empty():
		return messagekey.CommandsReplaceitemFailed, failed
	}
	inv.SetItem(at, it)
	return "", nil
}

// onMob puts the item in one of a mob's own slots, giving what on gives. As on BDS a worn slot takes any slot
// number, and the command says it did it also for an item the mob does not wear there.
func (w replacement) onMob(e player.EntityTarget, s mob.NamedSlots, it player.ItemStack, failed []string) (key string, params []string) {
	at := s.First
	if !s.Worn {
		at += int(w.slot)
		if at < 0 || int(w.slot) >= s.Count {
			return messagekey.CommandsReplaceitemBadSlotNumber, []string{strconv.Itoa(int(w.slot)), "0", strconv.Itoa(s.Last)}
		}
	}
	if w.keep && !e.MobItem(at).Empty() {
		return messagekey.CommandsReplaceitemFailed, failed
	}
	e.SetMobItem(at, it, s.Worn)
	return "", nil
}
