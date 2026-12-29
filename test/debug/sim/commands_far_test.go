package sim_test

import "testing"

// TestFarCoordinatesNameNoLoadedBlock: a block command at a coordinate past the world's 32-bit
// block coordinates answers that the place is out of the world, as one far inside them does,
// and never wraps to a block near 0, 0: neither a number past what a float can hold exactly
// (2^36+5 once landed in chunk 0 at x 5) nor one past every int (3e38 once wrote at 0 -60 0).
func TestFarCoordinatesNameNoLoadedBlock(t *testing.T) {
	const huge = "300000000000000000000000000000000000000"
	const past = "68719476741"
	runCommandCases(t, []commandCase{
		{"tp @s 0 -60 0", ""},
		{"setblock " + huge + " -60 0 diamond_block", `-setblock.outOfWorld`},
		{"testforblock 0 -60 0 air", `+testforblock.success ["0" "-60" "0"]`},
		{"testforblock " + huge + " 0 0 air", `-testforblock.outOfWorld`},
		{"summon armor_stand " + huge + " -60 0", `-summon.failed`},
		{"testfor @e[type=armor_stand]", `-generic.noTargetMatch`},
		{"setblock " + past + " -60 0 emerald_block", `-setblock.outOfWorld`},
		{"testforblock 5 -60 0 air", `+testforblock.success ["5" "-60" "0"]`},
		{"fill " + past + " -60 2 68719476742 -60 3 iron_block", `-fill.outOfWorld`},
		{"testforblock 5 -60 2 air", `+testforblock.success ["5" "-60" "2"]`},
		{"setblock 2147483648 -60 0 stone", `-setblock.outOfWorld`},
		{"setblock -2147483649 -60 0 stone", `-setblock.outOfWorld`},
	})
}
