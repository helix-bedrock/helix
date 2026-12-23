package sim_test

import "testing"

// TestSpreadPlayers runs /spreadplayers against the answers and landing places a running BDS
// gave: a block over the free one, on solid ground or lava, never in what hurts.
func TestSpreadPlayers(t *testing.T) {
	t.Parallel()
	const (
		ok     = `+spreadplayers.success.players ["1" "8.00" "8.00"]`
		unsafe = `-spreadplayers.failure.players.unsafe ["1" "8.00" "8.00" "10000"]`
		spread = "spreadplayers 8 8 0 1 @s"
		there  = `+testfor.success ["Probe"]`
	)
	runCommandCases(t, []commandCase{
		{"gamemode creative", ""},
		{"tp @s 8 105 4", ""},
		{"spreadplayers 8 8 -1 5 @s", `-generic.num.tooSmall ["-1.00" "0.00"]`},
		{"spreadplayers 8 8 5 4 @s", `-generic.num.tooSmall ["4.00" "6.00"]`},
		{"spreadplayers 8 8 0 1 nobody", `-generic.noTargetMatch`},
		{"fill 6 100 6 10 100 10 stone", `+fill.success ["25"]`},
		{spread, ok},
		{"testfor @s[x=6,y=101,z=6,dx=4,dy=2,dz=4]", there},
		{"fill 6 101 6 10 101 10 lava", ""},
		{spread, ok},
		{"testfor @s[x=6,y=102,z=6,dx=4,dy=2,dz=4]", there},
		{"fill 6 101 6 10 101 10 water", ""},
		{spread, unsafe},
		{"fill 6 101 6 10 101 10 oak_leaves", ""},
		{spread, ok},
		{"fill 6 101 6 10 101 10 fire", ""},
		{spread, unsafe},
		{"fill 6 101 6 10 101 10 air", ""},
		{"fill 6 100 6 10 100 10 magma", ""},
		{spread, unsafe},
		{"fill 6 100 6 10 100 10 stone", ""},
		{"fill 6 102 6 10 102 10 stone", ""},
		{spread, ok},
		{"testfor @s[x=6,y=103,z=6,dx=4,dy=2,dz=4]", there},
		{spread + " 102", unsafe},
		{spread + " 101", unsafe},
		{"fill 6 -64 6 10 105 10 air", ""},
		{"fill 6 319 6 10 319 10 stone", ""},
		{spread, unsafe},
		{spread + " 320", ok},
		{"testfor @s[x=6,y=320,z=6,dx=4,dy=2,dz=4]", there},
		{"tp @s 8 105 4", ""},
		{"spreadplayers ~0.5 ~4 0 0.5 @s", `-generic.num.tooSmall ["0.50" "1.00"]`},
		{"spreadplayers ~0.5 ~4 0 1 @s ~", `-spreadplayers.failure.players.unsafe ["1" "8.50" "8.00" "10000"]`},
		{"spreadplayers 9000 9000 0 1 @s", `+spreadplayers.success.players ["1" "9000.00" "9000.00"]`},
		{"testfor @s[x=8998,y=320,z=8998,dx=4,dy=2,dz=4]", there},
	})
}
