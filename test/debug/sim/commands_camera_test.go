package sim_test

import "testing"

// TestCameraCommand runs /camera against the answers a running BDS gave: each part of its forms once,
// each way to be refused, and what needs the free camera with it and without it.
func TestCameraCommand(t *testing.T) {
	t.Parallel()
	runCommandCases(t, []commandCase{
		{"camera @s set minecraft:free", `+camera.success ["Probe"]`},
		{"camera @s set free", `-camera.unknown.preset`},
		{"camera @s set minecraft:free default", `+camera.success ["Probe"]`},
		{"camera @s set minecraft:free pos 0 -50 0 rot 10 20", `+camera.success ["Probe"]`},
		{"camera @s set minecraft:free pos 0 -50 0 facing @s", `+camera.success ["Probe"]`},
		{"camera @s set minecraft:free pos 0 -50 0 facing @e[type=cow]", `-generic.noTargetMatch`},
		{"camera @s set minecraft:free rot 100 400", `-camera.invalid.pitch`},
		{"camera @s set minecraft:free ease 1.5 in_out_elastic default", `+camera.success ["Probe"]`},
		{"camera @s set minecraft:free ease 1 nosuch", `-generic.syntax ["ee ease 1 " "nosuch" ""]`},
		{"camera @s set minecraft:follow_orbit ease 1 linear rot 10 20 view_offset 1 2 entity_offset 1 2 3", `+camera.success ["Probe"]`},
		{"camera @s set minecraft:follow_orbit view_offset 100 200", `-camera.invalid.view.offset`},
		{"camera @s set minecraft:follow_orbit entity_offset 100 200 300", `-camera.invalid.entity.offset`},
		{"camera @s fade", `+camera.success ["Probe"]`},
		{"camera @s fade color 300 -2 3", `-camera.invalid.color`},
		{"camera @s fade time 1.5 0 0.5 color 255 128 0", `+camera.success ["Probe"]`},
		{"camera @s fade time 11 0 0", `-camera.invalid.time`},
		{"camera @s fov_set 60 2 linear", `+camera.success ["Probe"]`},
		{"camera @s fov_clear 1 in_quad", `+camera.success ["Probe"]`},
		{"camera @s target_entity @e[type=pig]", `-generic.wrongTargetCamera`},
		{"camera @s remove_target", `+camera.success ["Probe"]`},
		{"camera @s attach_to_entity @s", `+camera.success ["Probe"]`},
		{"camera @s attach_to_entity @e[type=pig]", `-generic.noTargetMatch`},
		{"camera @s detach_from_entity", `+camera.success ["Probe"]`},
		{"camera nosuch clear", `-generic.noTargetMatch`},
		{"camera @s set", `-generic.syntax ["era @s set" "" ""]`},
		{"camera @s bogus", `-generic.syntax ["camera @s " "bogus" ""]`},
		{"camera @s set minecraft:free", `+camera.success ["Probe"]`},
		{"camera @s target_entity @s", `+camera.success ["Probe"]`},
		{"camera @s target_entity @e[type=pig]", `-generic.noTargetMatch`},
		{"camera @s target_entity @s", `+camera.success ["Probe"]`},
		{"camera @s clear", `+camera.success ["Probe"]`},
		{"camera @s target_entity @e[type=cow]", `-generic.wrongTargetCamera`},
		{"camera @s play_spline nosuch", `-generic.wrongTargetCamera`},
	})
}

// TestControlSchemeCommand runs /controlscheme against the answers a running BDS gave:
// which cameras take which schemes.
func TestControlSchemeCommand(t *testing.T) {
	t.Parallel()
	runCommandCases(t, []commandCase{
		{"controlscheme @s set locked_player_relative_strafe", `+controlscheme.success ["Probe"]`},
		{"controlscheme @s set player_relative", `-controlscheme.failed ["Probe"]`},
		{"camera @s set minecraft:follow_orbit", `+camera.success ["Probe"]`},
		{"controlscheme @s set player_relative", `+controlscheme.success ["Probe"]`},
		{"controlscheme @s set camera_relative_strafe", `-controlscheme.failed ["Probe"]`},
		{"camera @s set minecraft:free", `+camera.success ["Probe"]`},
		{"controlscheme @s set camera_relative_strafe", `+controlscheme.success ["Probe"]`},
		{"controlscheme @s clear", `+controlscheme.success ["Probe"]`},
		{"controlscheme @s set nosuch", `-generic.syntax ["me @s set " "nosuch" ""]`},
		{"controlscheme nosuch clear", `-generic.noTargetMatch`},
	})
}
