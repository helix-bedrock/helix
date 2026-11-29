package main

import (
	"strconv"

	"github.com/helix-bedrock/helix/player"
)

// mobGroupCommand is a test command that adds a component group to the mobs near the player,
// such as minecraft:can_break_doors on zombies. Only with -testcmds.
const mobGroupCommand = "mobgroup"

// mobGroupRadius is the default reach of /mobgroup, in blocks.
const mobGroupRadius = 8

// mobGroup runs /mobgroup <group> [radius].
func mobGroup(p *player.Player, args []string) string {
	if len(args) == 0 || len(args) > 2 {
		return "Use: /mobgroup <component group> [radius], e.g. /mobgroup minecraft:can_break_doors"
	}
	radius := float32(mobGroupRadius)
	if len(args) == 2 {
		v, err := strconv.ParseFloat(args[1], 32)
		if err != nil || v <= 0 || v > 64 {
			return "The radius must be a number from 1 to 64."
		}
		radius = float32(v)
	}
	group := args[0]
	ok := p.Host().AddMobGroupNear(p, group, radius, func(n int) {
		p.Message("Added " + group + " to " + strconv.Itoa(n) + " mobs (it does nothing to mobs whose file has no such group).")
	})
	if !ok {
		return "Could not reach your region."
	}
	return ""
}
