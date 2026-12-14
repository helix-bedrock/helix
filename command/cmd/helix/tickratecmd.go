package main

import (
	"fmt"
	"strconv"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix/world"
)

// tickRateCommand is the test command that speeds the world up or slows it down.
const tickRateCommand = "tickrate"

// tickRate shows the world's tick rate, sets it (<tps>, 1 to 1000) or puts it back to BDS's
// 20 (reset).
func tickRate(srv *helix.Server, args []string) string {
	if len(args) == 0 {
		return fmt.Sprintf("The world runs at %g ticks a second (normal is %g); now %.1f TPS.", srv.TickRate(), world.MaxTPS, srv.TPS())
	}
	tps := world.MaxTPS
	if args[0] != "reset" {
		v, err := strconv.ParseFloat(args[0], 64)
		if err != nil || v < 1 || v > 1000 {
			return "Use: /tickrate <1-1000>, /tickrate reset, or /tickrate to see it"
		}
		tps = v
	}
	srv.SetTickRate(tps)
	return fmt.Sprintf("The world now runs at %g ticks a second (%gx normal).", srv.TickRate(), srv.TickRate()/world.MaxTPS)
}
