package mob

import (
	"slices"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/componentname"

	"github.com/helix-bedrock/helix/actor/mob/molang"
)

// playerHitTicks is how long after a player hurt a mob query.last_hit_by_player holds, as
// measured on BDS: a mob a player hit gives experience if its body goes within this time.
const playerHitTicks = 400

// molangFunc evaluates an expression for one mob, as a component's compiled Molang.
type molangFunc struct {
	e *molang.Expr
	m *Mob
}

func (f molangFunc) eval(behavior.Mob) float32 { return f.m.EvalMolang(f.e) }

// EvalMolang evaluates the expression for the mob. Runs: the mob's region.
func (m *Mob) EvalMolang(e *molang.Expr) float32 { return e.Eval(molangSelf{m}) }

// molangSelf is the mob as an expression asks about it.
type molangSelf struct{ *Mob }

// Variables implements molang.Subject.
func (m molangSelf) Variables() *molang.Variables { return &m.molangVars }

// Property implements molang.Subject.
func (m molangSelf) Property(name string) molang.Value {
	v, _ := m.inst.Property(name)
	return molang.Value{Number: v.Number, String: v.String, Text: v.IsString}
}

// Query implements molang.Subject.
func (m molangSelf) Query(q molang.Call, args molang.Args) float32 {
	switch q {
	case molang.QueryLastHitByPlayer:
		return molang.Bool(m.playerHitTime > 0)
	case molang.QueryIsBaby:
		return molang.Bool(m.Flag(behavior.FlagBaby))
	case molang.QueryHasAnyFamily:
		for i := range args {
			if slices.Contains(m.families, args.Text(i)) {
				return 1
			}
		}
		return 0
	case molang.QueryHeadInWater:
		return molang.Bool(m.UnderWater())
	case molang.QueryIsInWater:
		return molang.Bool(m.InWater())
	case molang.QueryHadComponentGroup:
		return molang.Bool(m.hasGroup(args.Text(0)))
	case molang.QueryIsOnGround:
		return molang.Bool(m.OnGround())
	case molang.QueryIsOnFire:
		return molang.Bool(m.Flag(flagOnFire))
	case molang.QueryIsUsingItem:
		return molang.Bool(m.Flag(behavior.FlagUsingItem))
	case molang.QueryVariant:
		return m.componentValue(componentname.Variant)
	case molang.QueryMarkVariant:
		return m.componentValue(componentname.MarkVariant)
	case molang.QuerySkinID:
		return m.componentValue(componentname.SkinID)
	case molang.QueryAngerLevel:
		// With or without an actor (the data passes this), the anger at the most annoying
		// nuisance; not checked against BDS's query.
		if m.states != nil && m.states.AngerLevel != nil {
			return float32(m.states.AngerLevel.Anger())
		}
		return 0
	case molang.QueryHealth:
		return m.hp.Value()
	case molang.QueryMaxHealth:
		return m.hp.Max()
	case molang.QueryEquipmentCount:
		return float32(m.equipmentCount())
	case molang.QueryScoreboard:
		// The mob's score in the named objective, 0 with no such objective, no score or no
		// scoreboard, as BDS answers.
		if m.rt.Scores != nil {
			if v, ok := m.rt.Scores(args.Text(0), int64(m.id)); ok {
				return float32(v)
			}
		}
		return 0
	}
	// player_level: nothing a mob has.
	return 0
}
