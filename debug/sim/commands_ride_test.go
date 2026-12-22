package sim

import "testing"

// TestRideCommand runs /ride and the vehicles of /summon against the answers a running BDS
// gave.
func TestRideCommand(t *testing.T) {
	t.Parallel()
	runCommandCases(t, []commandCase{
		{"tp @s 200 -60 200", ""},
		{"summon boat 203 -60 200", `+summon.success`},
		{"summon minecart 206 -60 200", `+summon.success`},
		{"summon pig 209 -60 200", `+summon.success`},
		{"summon cow 212 -60 200", `+summon.success`},
		{"summon zombie 218 -60 200", `+summon.success`},
		{"ride @s start_riding @e[type=boat]", `+ride.startRiding.success ["Probe"]`},
		{"ride @s start_riding @e[type=boat]", silent},
		{"ride @s start_riding @e[type=minecart]", `+ride.startRiding.success ["Probe"]`},
		{"ride @s start_riding @e[type=pig]", `-ride.startRiding.failure ["Probe"]`},
		{"ride @s start_riding @e[type=cow]", `-ride.startRiding.failure ["Probe"]`},
		{"ride @s stop_riding", `+ride.stopRiding.success ["Probe"]`},
		{"ride @s stop_riding", silent},
		{"ride @s start_riding @s", silent},
		{"ride @s start_riding nobody", `-generic.noTargetMatch`},
		{"ride nobody stop_riding", `-generic.noTargetMatch`},
		{"ride nobody summon_ride horse", `-generic.noTargetMatch`},
		{"ride @s start_riding @e", `-ride.startRiding.tooManyRides`},
		{"ride @e start_riding @e[type=boat] teleport_ride", `-ride.startRiding.tooManyRiders`},
		{"ride @e start_riding @e[type=boat] teleport_rider if_group_fits", `-ride.startRiding.groupDoesntFit`},
		{"ride @e[type=cow] start_riding @e[type=pig]", `-ride.startRiding.failure ["Cow"]`},
		{"ride @e[type=zombie] start_riding @e[type=pig]", `-ride.startRiding.failure ["Zombie"]`},
		{"ride @e[type=cow] start_riding @s", `-ride.startRiding.failure ["Cow"]`},
		{"ride @e[type=cow] start_riding @e[type=minecart]", `+ride.startRiding.success ["Cow"]`},
		{"ride @e[type=zombie] start_riding @e[type=minecart]", `-ride.startRiding.rideFull`},
		{"ride @e[type=zombie] start_riding @e[type=boat] teleport_ride", `+ride.startRiding.success ["Zombie"]`},
		{"ride @e[type=minecart] evict_riders", `+ride.evictRiders.success ["Minecart"]`},
		{"ride @e[type=minecart] evict_riders", silent},
		{"ride @e[type=minecart] summon_rider cow minecraft:entity_spawned Bessy", `+ride.summonRider.success ["Minecart"]`},
		{"ride @e[type=minecart] summon_rider nosuch", `-generic.syntax ["mon_rider " "nosuch" ""]`},
		{"ride @e[type=boat] summon_rider zombie", `+ride.summonRider.success ["Boat"]`},
		{"ride @e[type=boat] summon_rider zombie", `-ride.summonRider.fullRides ["Boat"]`},
		{"ride @e[name=Bessy] summon_rider zombie", `-ride.summonRider.failed ["Bessy"]`},
		{"ride @s summon_ride minecart", `+ride.summonRide.success ["Probe"]`},
		{"ride @s summon_ride minecart skip_riders", `+ride.summonRide.skipped ["Probe"]`},
		{"ride @s summon_ride boat no_ride_change", `+ride.summonRide.skipped ["Probe"]`},
		{"ride @s summon_ride boat reassign_rides", `+ride.summonRide.success ["Probe"]`},
		{"ride @s stop_riding", `+ride.stopRiding.success ["Probe"]`},
		{"ride @e[type=pig] summon_ride boat skip_riders minecraft:sink", `-ride.summonRide.notRideable`},
		{"ride @e[type=pig] summon_ride pig", `-ride.summonRide.failed ["Pig"]`},
		{"ride @s summon_ride nosuch", `-generic.syntax ["mmon_ride " "nosuch" ""]`},
		{"kill @e[type=!player]", ""},
		{"summon cow", ""},
		{"summon cow", ""},
		{"summon cow", ""},
		{"summon chest_boat ~20 ~ ~", ""},
		{"ride @e[type=cow] start_riding @e[type=chest_boat]", `+ride.startRiding.success ["Cow"] | -ride.startRiding.rideFullRidersLeft`},
	})
}
