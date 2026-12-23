package main

import (
	"strconv"

	"github.com/helix-bedrock/helix/actor/player"
)

// transformFastCommand is a test command that sets how long the transforming mobs near the
// player have left, such as a zombie villager being cured. Only with -testcmds.
const transformFastCommand = "transformfast"

// The defaults of /transformfast: 5 seconds left, mobs within 8 blocks.
const (
	transformFastSeconds = 5
	transformFastRadius  = 8
)

// transformFast runs /transformfast [seconds] [radius].
func transformFast(p *player.Player, args []string) string {
	if len(args) > 2 {
		return "Use: /transformfast [seconds left] [radius]"
	}
	secs, radius := float64(transformFastSeconds), float64(transformFastRadius)
	if len(args) >= 1 {
		v, err := strconv.ParseFloat(args[0], 64)
		if err != nil || v < 0 || v > 3600 {
			return "The seconds must be a number from 0 to 3600."
		}
		secs = v
	}
	if len(args) == 2 {
		v, err := strconv.ParseFloat(args[1], 32)
		if err != nil || v <= 0 || v > 64 {
			return "The radius must be a number from 1 to 64."
		}
		radius = v
	}
	ticks := int32(secs * ticksPerSecond)
	ok := p.Host().SetTransformTimerNear(p, ticks, float32(radius), func(n int) {
		p.Message("Set " + strconv.Itoa(n) + " transforming mobs to finish in " + strconv.FormatFloat(secs, 'f', -1, 64) + " s.")
	})
	if !ok {
		return "Could not reach your region."
	}
	return ""
}
