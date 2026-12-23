package main

import (
	"strconv"

	"github.com/helix-bedrock/helix/actor/player"
)

// hiveCommand is a test command that speeds up watching bees. Only with -testcmds.
const hiveCommand = "hive"

// hiveUse is the command's help line.
const hiveUse = "Use: /hive honey <0-5> (sets honey in hives within 8 blocks), or /hive rush (bees inside leave now)"

// hive runs /hive honey <n> or /hive rush on the hives and nests within 8 blocks of p.
func hive(p *player.Player, args []string) string {
	switch {
	case len(args) == 2 && args[0] == wordHoney:
		n, err := strconv.ParseInt(args[1], 10, 32)
		if err != nil || n < 0 || n > 5 {
			return "The honey level must be 0 to 5."
		}
		if !p.Host().HiveTest(p, int32(n), false) {
			return "Could not reach your world."
		}
		return "Setting honey to " + args[1] + " in hives and nests within 8 blocks."
	case len(args) == 1 && args[0] == wordRush:
		if !p.Host().HiveTest(p, -1, true) {
			return "Could not reach your world."
		}
		return "Bees inside hives and nests within 8 blocks leave now (not at night or in rain)."
	}
	return hiveUse
}
