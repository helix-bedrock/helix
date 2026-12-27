package vanilla

import (
	"math"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
)

// /transfer as BDS 1.26.70 has it: only the server's owner may use it.

var transferSpec = command.Spec{
	Name: commandname.Transfer, Permission: command.Owner,
	Overloads: []command.Runnable{transfer{}},
}

// transfer is /transfer <pfidOrMSA> <server> [port].
type transfer struct {
	Player string `cmd:"pfidOrMSA"`
	Server string
	Port   command.Optional[int32]
}

// Run sends the player with that Xbox user ID or name to another server; the port is 0 when none
// is given, as BDS sends it.
func (c transfer) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	p, ok := h.Server().FindXUID(c.Player)
	if !ok {
		p, ok = h.Server().FindName(c.Player)
	}
	switch {
	case !ok:
		out.Fail(command.KeyNoPlayer)
	case c.Port.Value < 0 || c.Port.Value > math.MaxUint16:
		out.Fail(messagekey.CommandsTransferserverInvalidPort)
	default:
		p.Transfer(c.Server, uint16(c.Port.Value)) //nolint:gosec // checked above
		out.Success(messagekey.CommandsTransferserverSuccessful)
	}
}
