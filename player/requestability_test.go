package player

import (
	"testing"

	"github.com/helix-bedrock/protocol/packet"
)

// A client gets flying for itself when it may fly, and never anything else.
func TestRequestAbility(t *testing.T) {
	t.Parallel()
	const mayFly, survival = true, false
	for name, c := range map[string]struct {
		operator, mayFly bool
		ability          int32
		value            any
		flies            bool
	}{
		"member asks to fly":                {false, survival, packet.AbilityFlying, true, false},
		"member asks for no-clip":           {false, survival, packet.AbilityNoClip, true, false},
		"member asks to be able to fly":     {false, survival, packet.AbilityMayFly, true, false},
		"member asks for the commands":      {false, survival, packet.AbilityOperatorCommands, true, false},
		"operator asks for no-clip":         {true, survival, packet.AbilityNoClip, true, false},
		"flier asks for the commands":       {false, mayFly, packet.AbilityOperatorCommands, true, false},
		"flier asks with a number":          {false, mayFly, packet.AbilityFlying, float32(1), false},
		"flier asks with nothing":           {false, mayFly, packet.AbilityFlying, nil, false},
		"an ability below the first":        {false, mayFly, -1, true, false},
		"an ability above the last":         {false, mayFly, packet.AbilityCount, true, false},
		"a number whose low byte is flying": {false, mayFly, 256 + packet.AbilityFlying, true, false},
		"flier asks to fly":                 {false, mayFly, packet.AbilityFlying, true, true},
		"operator asks to fly":              {true, survival, packet.AbilityFlying, true, true},
	} {
		t.Run(name, func(t *testing.T) {
			op, p, _, _ := permissionGame(t)
			if c.operator {
				p = op
			}
			p.gameMode = GameModeSurvival
			p.abilities.SetFlag(AbilityLayerBase, AbilityMayFly, c.mayFly)
			want := p.abilities
			want.SetFlag(AbilityLayerBase, AbilityFlying, c.flies)
			handleRequestAbility(p, &packet.RequestAbility{Ability: c.ability, Value: c.value})
			if p.abilities != want {
				t.Fatalf("abilities %+v, want %+v", p.abilities, want)
			}
			if !c.flies {
				return
			}
			if handleRequestAbility(p, &packet.RequestAbility{Ability: packet.AbilityFlying, Value: false}); p.Flying() {
				t.Error("still flying")
			}
		})
	}
}
