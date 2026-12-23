package vanilla

import (
	"math"
	"strconv"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /enchant as BDS 1.26.70 has it.

var enchantSpec = command.Spec{
	Name: commandname.Enchant, Permission: command.GameDirectors,
	Overloads: []command.Runnable{enchantName{}, enchantID{}},
}

// enchantName is /enchant <player> <enchantmentName> [level].
type enchantName struct {
	Player          command.Targets
	EnchantmentName command.Enchant
	Level           command.Optional[int32]
}

// enchantID is /enchant <player> <enchantmentId> [level].
type enchantID struct {
	Player        command.Targets
	EnchantmentID int32 `cmd:"enchantmentId"`
	Level         command.Optional[int32]
}

// Run enchants the held items by the enchantment's name.
func (c enchantName) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	for _, e := range h.Enchantments() {
		if identifier.Short(e.Name) == string(c.EnchantmentName) {
			enchantHeld(src, out, h, c.Player.List, e, c.Level)
			return
		}
	}
	out.Fail(messagekey.CommandsEnchantNotFound, string(c.EnchantmentName))
}

// Run enchants the held items by the enchantment's ID, read as BDS does: only its low byte.
func (c enchantID) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	id := int16(c.EnchantmentID & math.MaxUint8) //nolint:gosec // one byte
	e, ok := h.Enchantment(id)
	if !ok {
		out.Fail(messagekey.CommandsEnchantNotFound, strconv.Itoa(int(id)))
		return
	}
	enchantHeld(src, out, h, c.Player.List, e, c.Level)
}

// enchantHeld puts the enchantment on what each target holds. A level out of range fails before
// any target is looked at. An item takes it only if it ends at exactly the level asked for: one
// that has it at that level or higher refuses.
func enchantHeld(src command.Source, out *command.Output, h *player.Host, targets []command.Target, e player.Enchantment, given command.Optional[int32]) {
	level := int32(1)
	if given.Set {
		level = given.Value
	}
	if !inRange(out, level, 1, e.MaxLevel) {
		out.Fail(messagekey.CommandsEnchantInvalidLevel, "%"+e.Translation, strconv.Itoa(int(level)))
		return
	}
	const noItem, refused, done = 0, 1, 2
	tally(src, out, targets, []verdict{
		{key: messagekey.CommandsEnchantNoItem}, {key: messagekey.CommandsEnchantCantEnchant}, {key: messagekey.CommandsEnchantSuccess, ok: true},
	}, func(t command.Target) int {
		held := player.TargetHeld(t)
		if held.Empty() {
			return noItem
		}
		it, ok := h.AddEnchant(held, e.ID, int16(level)) //nolint:gosec // at most MaxLevel
		if !ok || levelOf(it, e.ID) != level || !player.SetTargetHeld(t, it) {
			return refused
		}
		return done
	})
}

// levelOf is the level an item has of an enchantment, 0 for none.
func levelOf(it player.ItemStack, id int16) int32 {
	for _, v := range it.Enchants() {
		if v.ID == id {
			return int32(v.Level)
		}
	}
	return 0
}
