package main

import (
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix-data/commandword"
)

// borderBlocksCommand turns the walls of border blocks on or off (a Helix switch, not in
// BDS). Only with -testcmds.
const borderBlocksCommand = "borderblocks"

// borderBlocks runs /borderblocks <on|off>.
func borderBlocks(srv *helix.Server, args []string) string {
	if len(args) != 1 || (args[0] != commandword.On && args[0] != commandword.Off) {
		return "Use: /borderblocks <on|off>"
	}
	srv.SetBorderBlocks(args[0] == commandword.On)
	return "Border blocks are " + args[0] + " until the server stops."
}
