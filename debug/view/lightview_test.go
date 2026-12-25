package view

import "testing"

// TestLightColour checks the non-spawn colours: red 0, gold 1-7, yellow 8-14, green 15.
func TestLightColour(t *testing.T) {
	want := map[uint8]uint8{0: lightRed, 1: lightGold, 7: lightGold, 8: lightYellow, 14: lightYellow, 15: lightGreen}
	for v, c := range want {
		if got := lightColour(v); got != c {
			t.Errorf("lightColour(%d) = %d, want %d", v, got, c)
		}
	}
}

// TestLightSpawnClass checks spawn mode's colours follow the spawner's rules: any block
// light or a brightness of 8 fails the monster darkness check, and 11 is the highest
// brightness a hostile rule takes.
func TestLightSpawnClass(t *testing.T) {
	cases := []struct {
		block, bright, want uint8
	}{
		{0, 0, lightRed},
		{0, 7, lightRed},
		{0, 8, lightYellow},
		{1, 1, lightYellow},
		{7, 7, lightYellow},
		{0, 11, lightYellow},
		{11, 11, lightYellow},
		{0, 12, lightGreen},
		{15, 15, lightGreen},
	}
	for _, c := range cases {
		if got := lightSpawnClass(c.block, c.bright); got != c.want {
			t.Errorf("lightSpawnClass(%d, %d) = %d, want %d", c.block, c.bright, got, c.want)
		}
	}
}

// TestLightLabel checks each mode reads the right value and colour, and spawn mode takes
// the sky darkening off the sky light only.
func TestLightLabel(t *testing.T) {
	cases := []struct {
		mode, sky, block, darken uint8
		want                     string
	}{
		{lightModeBlock, 15, 3, 0, "§63"},
		{lightModeSky, 15, 3, 11, "§a15"},
		{lightModeMax, 4, 9, 0, "§e9"},
		{lightModeSpawn, 15, 0, 11, "§c4"},
		{lightModeSpawn, 15, 0, 4, "§e11"},
		{lightModeSpawn, 15, 0, 0, "§a15"},
		{lightModeSpawn, 0, 2, 0, "§e2"},
		{lightModeSpawn, 3, 0, 10, "§c0"},
	}
	for _, c := range cases {
		if got := lightLabel(c.mode, c.sky, c.block, c.darken); got != c.want {
			t.Errorf("lightLabel(%d, %d, %d, %d) = %q, want %q", c.mode, c.sky, c.block, c.darken, got, c.want)
		}
	}
	if n := testing.AllocsPerRun(100, func() { _ = lightLabel(lightModeSpawn, 12, 0, 3) }); n != 0 {
		t.Errorf("lightLabel allocates %v times", n)
	}
}
