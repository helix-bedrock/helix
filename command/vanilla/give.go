package vanilla

import (
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.60's /give (GiveCommand: setup, execute): give <player>
// <itemName> [amount] [data] [components]. Of the components, can_place_on and can_destroy are
// built (givecomponents.go).

// giveMax is the most amount and data take, as BDS checks them.
const giveMax = 0x7fff

var give = command.Spec{
	Name: commandname.Give, Permission: command.GameDirectors,
	Overloads: []command.Runnable{giveOverload{}},
}

// giveOverload is /give's one overload.
type giveOverload struct {
	Player     command.Targets
	ItemName   command.Item `cmd:"itemName"`
	Amount     command.Optional[int32]
	Data       command.Optional[int32]
	Components command.Optional[command.JSON]
}

// Run gives every target the items, each on its own region: whole stacks into the
// inventory, what does not fit dropped at the player.
func (c giveOverload) Run(_ command.Source, out *command.Output) {
	amount, data := int32(1), int32(0)
	if c.Amount.Set {
		amount = c.Amount.Value
	}
	if c.Data.Set {
		data = c.Data.Value
	}
	if !inRange(out, amount, 1, giveMax) || !inRange(out, data, 0, giveMax) {
		return
	}
	var names []string
	var shown string
	for _, t := range c.Player.List {
		p, ok := t.(*player.Player)
		if !ok {
			continue
		}
		item, ok := p.Host().CommandItem(string(c.ItemName), 1, int16(data)) //nolint:gosec // checked above
		if !ok {
			out.Fail(messagekey.CommandsGiveItemNotFound, string(c.ItemName))
			return
		}
		if c.Components.Set {
			var msg string
			if item, msg, ok = applyComponents(p.Host(), item, string(c.Components.Value)); !ok {
				componentFailed(out, msg)
				return
			}
		}
		names = append(names, p.Name())
		shown = player.ItemShownName(item)
		p.Run(func(p *player.Player) { giveItems(p, item, amount, shown) })
	}
	if len(names) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	out.Success(messagekey.CommandsGiveSuccess, shown, strconv.Itoa(int(amount)), strings.Join(names, ", "))
}

// componentFailed reports components that could not be set: BDS's own message, or its
// commands.generic.componentError when there was none.
func componentFailed(out *command.Output, msg string) {
	if msg == "" {
		out.Fail(messagekey.CommandsGenericComponentError)
		return
	}
	out.Error(msg)
}

// giveItems puts amount of an item on a player in whole stacks, drops the rest and tells
// the player. Runs: the player's region.
func giveItems(p *player.Player, item player.ItemStack, amount int32, name string) {
	most := int32(max(p.Host().MaxStack(item.Name), 1)) //nolint:gosec // stack sizes are small
	for left := amount; left > 0; {
		s := item
		s.Count = uint8(min(left, most)) //nolint:gosec // at most a max stack
		left -= int32(s.Count)
		if rest := p.Give(s); !rest.Empty() {
			p.Drop(rest)
		}
	}
	p.MessageTranslated(messagekey.CommandsGiveSuccessRecipient, name, strconv.Itoa(int(amount)))
}
