package main

import (
	"strconv"

	"github.com/helix-bedrock/helix/player"
)

// mobEventCommand is a test command that runs an event of their own file on the mobs near
// the player, such as minecraft:oxidize_copper on copper golems. Only with -testcmds.
const mobEventCommand = "mobevent"

// mobEvent runs /mobevent <event> [radius].
func mobEvent(p *player.Player, args []string) string {
	if len(args) == 0 || len(args) > 2 {
		return "Use: /mobevent <event> [radius], e.g. /mobevent minecraft:oxidize_copper"
	}
	radius := float32(mobGroupRadius)
	if len(args) == 2 {
		v, err := strconv.ParseFloat(args[1], 32)
		if err != nil || v <= 0 || v > 64 {
			return "The radius must be a number from 1 to 64."
		}
		radius = float32(v)
	}
	event := args[0]
	ok := p.Host().RunMobEventNear(p, event, radius, func(n int) {
		p.Message("Ran " + event + " on " + strconv.Itoa(n) + " mobs (it does nothing to mobs whose file has no such event).")
	})
	if !ok {
		return "Could not reach your region."
	}
	return ""
}
