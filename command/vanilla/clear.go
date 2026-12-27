package vanilla

import (
	"strconv"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.60's /clear (ClearCommand: setup, execute): clear [player]
// [itemName] [data] [maxCount]. With no player it clears whoever runs it. data -1 matches any
// aux value, maxCount -1 takes every match and 0 only counts them (commands.clear.testing).
// It takes from the inventory, armour, offhand and the UI slots (cursor, crafting grid).
// Read from BDS: the keys, the four arguments and the lower limit of -1; the order the slots
// are emptied in is Helix's.

var clearSpec = command.Spec{
	Name: commandname.Clear, Permission: command.GameDirectors,
	Overloads: []command.Runnable{clearOverload{}},
}

// clearOverload is /clear's one overload, every argument optional.
type clearOverload struct {
	Player   command.Optional[command.Targets]
	ItemName command.Optional[command.Item] `cmd:"itemName"`
	Data     command.Optional[int32]
	MaxCount command.Optional[int32] `cmd:"maxCount"`
}

// clearRule is what one /clear takes.
type clearRule struct {
	// item is the item's name, "" for any; data its data value, -1 for any.
	item string
	data int32
	// max is how many to take, -1 for all, 0 to only count.
	max int32
}

// Run clears every target. One on the runner's own region is cleared at once and answered
// in the output; one elsewhere is cleared on its own region's next tick, and a player who ran
// the command is told the result then (another source gets no line for it).
func (c clearOverload) Run(src command.Source, out *command.Output) {
	rule := clearRule{data: -1, max: -1}
	if c.Data.Set {
		rule.data = c.Data.Value
	}
	if c.MaxCount.Set {
		rule.max = c.MaxCount.Value
	}
	if !inRange(out, rule.data, -1, giveMax) || !inRange(out, rule.max, -1, 1<<31-1) {
		return
	}
	targets, ok := onlyPlayers(out, targetsOr(src, c.Player))
	if !ok {
		return
	}
	if c.ItemName.Set {
		h := targets[0].Host()
		item, ok := h.NewItem(string(c.ItemName.Value), 1, 0)
		if !ok && c.Data.Set {
			// An old name whose data value says which item is meant: spawn_egg 51.
			if item, ok = h.CommandItem(string(c.ItemName.Value), 1, int16(max(rule.data, 0))); ok { //nolint:gosec // checked above
				rule.data = item.Data()
			}
		}
		if !ok {
			out.Fail(messagekey.CommandsGiveItemNotFound, string(c.ItemName.Value))
			return
		}
		rule.item = item.Name
	}
	onEach(src, out, targets, func(p *player.Player) (string, []string, bool) {
		key, params := clearPlayer(p, rule)
		return key, params, key != messagekey.CommandsClearFailureNoItems
	})
}

// clearPlayer takes what the rule matches from a player and returns the message for it.
// Runs: the player's region.
func clearPlayer(p *player.Player, rule clearRule) (string, []string) {
	left := rule.max
	n := 0
	for _, inv := range [...]*player.Inventory{p.Inventory(), p.Armour(), p.Offhand(), p.UI()} {
		for i, size := 0, inv.Size(); i < size; i++ {
			s := inv.Item(i)
			if s.Empty() || rule.item != "" && s.Name != rule.item || rule.data != -1 && s.Data() != rule.data {
				continue
			}
			take := int32(s.Count)
			if rule.max >= 0 {
				if rule.max > 0 {
					take = min(take, left)
					left -= take
				}
			}
			n += int(take)
			if rule.max != 0 && take > 0 {
				s.Count -= uint8(take) //nolint:gosec // at most the stack's count
				if s.Count == 0 {
					s = player.ItemStack{}
				}
				inv.SetItem(i, s)
			}
			if rule.max > 0 && left == 0 {
				break
			}
		}
		if rule.max > 0 && left == 0 {
			break
		}
	}
	count := strconv.Itoa(n)
	switch {
	case n == 0:
		return messagekey.CommandsClearFailureNoItems, []string{p.Name()}
	case rule.max == 0:
		return messagekey.CommandsClearTesting, []string{p.Name(), count}
	}
	return messagekey.CommandsClearSuccess, []string{p.Name(), count}
}
