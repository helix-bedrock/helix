package vanilla

import (
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// /damage as BDS 1.26.70 has it.

var damageSpec = command.Spec{
	Name: "damage", Description: "commands.damage.description", Permission: command.GameDirectors,
	Overloads: []command.Runnable{damagePlain{}, damageBy{}},
}

// damageCause is a cause of damage by its name.
type damageCause string

// Type is the enum's name in BDS.
func (damageCause) Type() string { return "DamageCause" }

// Options are the causes, in BDS's order.
func (damageCause) Options(command.Source) []string {
	return []string{
		"piston", "lava", "campfire", "fire", "anvil", "magma", "soul_campfire", "falling_block", "wither",
		"fireworks", "thorns", "none", "entity_attack", "contact", "fly_into_wall", "projectile", "fire_tick",
		"charging", "stalactite", "lightning", "drowning", "entity_explosion", "magic", "self_destruct",
		"freezing", "override", "void", "starve", "suffocation", "stalagmite", "fall", "temperature",
		"ram_attack", "block_explosion", "sonic_boom", "mace_smash",
	}
}

// damagePlain is /damage <target> <amount> [cause].
type damagePlain struct {
	Target command.Targets
	Amount int32
	Cause  command.Optional[damageCause]
}

// damageBy is /damage <target> <amount> <cause> entity <damager>.
type damageBy struct {
	Target  command.Targets
	Amount  int32
	Cause   damageCause
	Origin  command.Literal `cmd:"entity"`
	Damager command.Targets
}

// Run hurts the targets by nobody.
func (c damagePlain) Run(src command.Source, out *command.Output) {
	cause := damageCause("none")
	if c.Cause.Set {
		cause = c.Cause.Value
	}
	damage(src, out, c.Target.List, c.Amount, cause, nil)
}

// Run hurts the targets by one entity.
func (c damageBy) Run(src command.Source, out *command.Output) {
	switch {
	case c.Amount < 0:
		inRange(out, c.Amount, 0, c.Amount)
	case len(c.Damager.List) > 1:
		out.Fail("commands.damage.tooManySources")
	default:
		damage(src, out, c.Target.List, c.Amount, c.Cause, c.Damager.List[0])
	}
}

// damage hurts every target and names those it could hurt, then those it could not.
func damage(src command.Source, out *command.Output, targets []command.Target, amount int32, name damageCause, by command.Target) {
	if amount < 0 {
		inRange(out, amount, 0, amount)
		return
	}
	cause, _ := player.DamageCauseNamed(string(name)) // the parser only lets known names in
	const done, failed = 0, 1
	tally(src, out, targets, []verdict{
		{key: "commands.damage.success", ok: true}, {key: "commands.damage.failed"},
	}, func(t command.Target) int {
		if player.DamageTarget(t, float32(amount), cause, by) {
			return done
		}
		return failed
	})
}
