package vanilla

import (
	"fmt"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/pack"
)

// packStackSpec is /packstack: the packs players are sent, or those the world runs with.
var packStackSpec = command.Spec{
	Name: commandname.Packstack, Permission: command.Any,
	Overloads: []command.Runnable{packStack{}},
}

// packSide is whose packs /packstack prints.
type packSide string

// Type is the list's name in BDS.
func (packSide) Type() string { return commandenum.StackType }

// packVerbose asks /packstack for all it knows of each pack.
type packVerbose string

// Type is the list's name in BDS, which is its only word.
func (packVerbose) Type() string { return commandword.Verbose }

// packNoVanilla leaves the game's own packs out of /packstack.
type packNoVanilla string

// Type is the list's name in BDS, which is its only word.
func (packNoVanilla) Type() string { return commandword.ExcludeVanilla }

// packStack is /packstack <stackType> [verbose] [exclude-vanilla].
type packStack struct {
	StackType      packSide                        `cmd:"stackType"`
	Verbose        command.Optional[packVerbose]   `cmd:"verbose"`
	ExcludeVanilla command.Optional[packNoVanilla] `cmd:"exclude-vanilla"`
}

// noPacks is the answer when there is no pack to print.
const noPacks = "No packs found"

// Run prints each pack, the topmost first. Helix loads the game's own content without packs and sends
// players none, so the client's list is empty and there is nothing exclude-vanilla could leave out.
func (c packStack) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	var stack pack.Stack
	if c.StackType != commandword.Client {
		stack = h.Packs()
	}
	for _, p := range stack {
		if c.Verbose.Set {
			out.Print(fmt.Sprintf("Pack Name: %s\n  UUID: %s\n  Type: Behavior\n  Version: %s\n\n", p.Name, p.ID, p.Version))
		} else {
			out.Print(fmt.Sprintf("%s (%s)\n", p.Name, p.Version))
		}
	}
	if len(stack) == 0 {
		out.Print(noPacks)
	}
}
