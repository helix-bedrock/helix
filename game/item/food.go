package item

import (
	"github.com/helix-bedrock/helix-data/itemcomponent"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/server/registry"
)

// foodEffectTicks turns a food effect's seconds into ticks.
const foodEffectTicks = 20

// FoodEffect is an effect a food may give.
type FoodEffect struct {
	ID, Amplifier int32
	// Duration is in ticks.
	Duration int32
	// Chance is 0 to 1.
	Chance float32
}

// Food is what eating an item does, from the item's own data.
type Food struct {
	Nutrition          int32
	SaturationModifier float32
	CanAlwaysEat       bool
	// Duration is how many ticks eating takes.
	Duration int32
	// Becomes names the item left over, such as a bowl.
	Becomes string
	Effects []FoodEffect
	// RemoveEffects are the effect IDs eating it takes away (remove_effects: the honey
	// bottle's poison).
	RemoveEffects []int32
	// OnUseAction is what eating it does besides feeding (on_use_action): "chorus_teleport"
	// moves the player within OnUseRange blocks each way on x, y and z.
	OnUseAction string
	OnUseRange  [3]float32
	// CooldownType and CooldownTime are the cooldown eating it starts, in ticks; while it
	// runs the food is not eaten.
	CooldownType string
	CooldownTime int32
}

// Foods reads every item's food from its item data.
func Foods(items *registry.Items) map[string]Food {
	foods := map[string]Food{}
	items.Each(func(t registry.ItemType) {
		if f, ok := foodFromComponents(t.Components); ok {
			foods[t.Name] = f
		}
	})
	return foods
}

// foodFromComponents reads a food from an item's component data.
func foodFromComponents(item map[string]any) (Food, bool) {
	m, ok := itemcomponent.Fields(item, itemcomponent.Food)
	if !ok {
		return Food{}, false
	}
	f := Food{Nutrition: nbtnum.Int(m[itemcomponent.Nutrition]), SaturationModifier: nbtnum.Float(m[itemcomponent.SaturationModifier]), CanAlwaysEat: nbtnum.Int(m[itemcomponent.CanAlwaysEat]) != 0}
	if use, ok := itemcomponent.Fields(item, itemcomponent.UseModifiers); ok && use[itemcomponent.StartUsing] == itemcomponent.StartUsingAlways {
		f.CanAlwaysEat = true // the apple, which the food itself does not say
	}
	f.Becomes, _ = m[itemcomponent.UsingConvertsTo].(string)
	if v := itemcomponent.In(item, itemcomponent.UseDurationComponent); v != nil {
		f.Duration = nbtnum.Int(v)
	} else if props, ok := itemcomponent.Fields(item, itemcomponent.Properties); ok {
		f.Duration = nbtnum.Int(props[itemcomponent.UseDuration])
	}
	f.RemoveEffects = nbtnum.Ints(m[itemcomponent.RemoveEffects])
	f.OnUseAction = onUseAction(m[itemcomponent.OnUseAction])
	if reach := nbtnum.Floats(m[itemcomponent.OnUseRange]); len(reach) == len(f.OnUseRange) {
		copy(f.OnUseRange[:], reach)
	}
	f.CooldownType, _ = m[itemcomponent.CooldownType].(string)
	f.CooldownTime = nbtnum.Int(m[itemcomponent.CooldownTime])
	if list, ok := m[itemcomponent.Effects].([]any); ok {
		for _, e := range list {
			if em, ok := e.(map[string]any); ok {
				f.Effects = append(f.Effects, FoodEffect{
					ID: nbtnum.Int(em[itemcomponent.EffectID]), Amplifier: nbtnum.Int(em[itemcomponent.EffectAmplifier]),
					Duration: nbtnum.Int(em[itemcomponent.EffectDuration]) * foodEffectTicks, Chance: nbtnum.Float(em[itemcomponent.EffectChance]),
				})
			}
		}
	}
	return f, true
}

// onUseAction reads a food's on_use_action: the name, or BDS's number in the item's network
// data (0 chorus_teleport, 1 suspicious_stew_effect, -1 none).
func onUseAction(v any) string {
	if name, ok := v.(string); ok {
		return name
	}
	switch nbtnum.Int(v) {
	case 0:
		if v != nil {
			return OnUseChorusTeleport
		}
	case 1:
		return OnUseSuspiciousStew
	}
	return ""
}

// OnUseChorusTeleport is the on_use_action that teleports.
const OnUseChorusTeleport = "chorus_teleport"

// OnUseSuspiciousStew is the suspicious stew's on_use_action: the effect of its flower.
const OnUseSuspiciousStew = "suspicious_stew_effect"
