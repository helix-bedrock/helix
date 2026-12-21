package sim

import "testing"

// TestDamageCommand runs /damage against the answers a running BDS gave.
func TestDamageCommand(t *testing.T) {
	runCommandCases(t, []commandCase{
		{"tp @s 0 100 0", ""},
		{"gamemode survival", ""},
		{"gamerule falldamage false", ""},
		{"effect @s slow_falling 1000 0 true", ""},
		{"damage @s -1", `-generic.num.tooSmall ["-1" "0"]`},
		{"damage nobody -1", `-generic.noTargetMatch`},
		{"damage @s 1 suicide", `-generic.syntax ["mage @s 1 " "suicide" ""]`},
		{"damage @s 1 all", `-generic.syntax ["mage @s 1 " "all" ""]`},
		{"damage @s 0", `+damage.success ["Probe"]`},
		{"damage @s 1 fall", `-damage.failed ["Probe"]`},
		{"damage @s 1 drowning", `+damage.success ["Probe"]`},
		{"damage @s 1 projectile entity @s", `+damage.success ["Probe"]`},
		{"gamerule firedamage false", ""},
		{"damage @s 1 fire", `-damage.failed ["Probe"]`},
		{"gamerule firedamage true", ""},
		{"damage @s 1 fire", `+damage.success ["Probe"]`},
		{"effect @s fire_resistance 100 1", ""},
		{"damage @s 1 fire", `-damage.failed ["Probe"]`},
		{"effect @s resistance 100 4", ""},
		{"damage @s 1", `+damage.success ["Probe"]`},
		{"gamemode creative", ""},
		{"damage @s 0", `+damage.success ["Probe"]`},
		{"damage @s 100 void", `-damage.failed ["Probe"]`},
		{"summon cow 0 100 0", ""},
		{"damage @e[type=cow] 0", `+damage.success ["cow"]`},
		{"damage @e[type=cow] 1", `+damage.success ["cow"]`},
		{"damage @e[type=cow] 1 entity_attack entity @e[type=cow]", `+damage.success ["cow"]`},
		{"damage @e[type=cow] 1 entity_attack entity nobody", `-generic.noTargetMatch`},
		{"damage @e[type=cow] 1 entity_attack entity @e", `-damage.tooManySources`},
		{"damage @e 1", `+damage.success ["cow"] | -damage.failed ["Probe"]`},
		{"damage @e[type=cow] 1000", `+damage.success ["cow"]`},
		{"summon armor_stand 1 100 0", ""},
		{"damage @e[type=armor_stand] 1", `-damage.failed ["armor_stand"]`},
		{"damage @e[type=armor_stand] 5 block_explosion", `+damage.success ["armor_stand"]`},
		{"testfor @e[type=armor_stand]", `-generic.noTargetMatch`},
	})
}
