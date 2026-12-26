package vanilla

import (
	"encoding/json"
	"errors"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/allowlist"
)

// allowlistSpec is /allowlist, and /whitelist, as BDS 1.26.70 has it: for the console.
var allowlistSpec = command.Spec{
	Name: commandname.Allowlist, Permission: command.Owner, Aliases: []string{whitelistName},
	Overloads: []command.Runnable{allowList{}},
}

// whitelistName is /allowlist's older name.
const whitelistName = "whitelist"

// allowAction is what /allowlist does.
type allowAction string

// Type is the list's name in BDS.
func (allowAction) Type() string { return commandenum.AllowListAction }

// allowList is /allowlist <on|off|list|reload|add|remove> [name].
type allowList struct {
	Action allowAction              `cmd:"action"`
	Name   command.Optional[string] `cmd:"name"`
}

// allowListing is the answer to /allowlist list, which tools read.
type allowListing struct {
	// Command is the command answering.
	Command string `json:"command"`
	// Result are the entries; null when there are none.
	Result []allowlist.Entry `json:"result"`
}

// What the answer to /allowlist list stands between.
const (
	listingStart = "###* "
	listingEnd   = "\n *###"
)

// Run changes or lists the allowlist.
func (c allowList) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	l, name := h.Allowlist(), c.Name.Value
	if l == nil {
		out.Error("This server has no allowlist.")
		return
	}
	// tell answers for a name that was listed or not.
	tell := func(err error, done, failed string) {
		if err != nil {
			out.Fail(failed, name)
			return
		}
		out.Success(done, name)
	}
	switch c.Action {
	case commandword.Add:
		tell(l.Add(name), messagekey.CommandsAllowlistAddSuccess, messagekey.CommandsAllowlistAddFailed)
	case commandword.Remove:
		tell(l.Remove(name), messagekey.CommandsAllowlistRemoveSuccess, messagekey.CommandsAllowlistRemoveFailed)
	case commandword.On:
		if errors.Is(l.SetOn(true), allowlist.ErrNotTrusted) {
			out.Fail(messagekey.CommandsAllowlistNoOnlineAuth)
			return
		}
		out.Success(messagekey.CommandsAllowlistEnabled)
	case commandword.Off:
		_ = l.SetOn(false) // it can always be off
		out.Success(messagekey.CommandsAllowlistDisabled)
	case commandword.Reload:
		if err := l.Reload(); err != nil {
			out.Errorf("Cannot read the allowlist: %v", err)
			return
		}
		out.Success(messagekey.CommandsAllowlistReloaded)
	case commandword.List:
		text, _ := json.Marshal(allowListing{Command: commandname.Allowlist, Result: l.List()}) // always encodes
		out.Print(listingStart + string(text) + listingEnd)
	}
}
