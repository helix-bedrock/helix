// Package spear reads what the vanilla items' files say about spears: their charge, their stab, its sounds
// and its cooldown. What a charge does each tick is in actor/mob and actor/player.
//
// API: internal (tables of the engine; actor/player is the way to a spear).
package spear

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/world"
)

// ticksPerSecond turns the files' seconds into ticks.
const ticksPerSecond = float32(time.Second / world.TickDuration)

// cooldownAttack is the type of an item cooldown that starts with an attack, not with a use.
const cooldownAttack = "attack"

// Condition is one of a kinetic weapon's damage, knockback or dismount conditions.
type Condition struct {
	// MinSpeed is the least speed of the wielder along its look, MinRelativeSpeed the least
	// speed of the wielder towards the target, both in blocks a second; 0 is no limit.
	MinSpeed         float32 `json:"min_speed"`
	MinRelativeSpeed float32 `json:"min_relative_speed"`
	// MaxDuration is how many ticks after the delay the condition still holds; negative
	// holds for as long as the charge lasts.
	MaxDuration int32 `json:"max_duration"`
}

// Weapon is an item's minecraft:kinetic_weapon component.
type Weapon struct {
	// Delay is how many ticks the charge waits before it hits.
	Delay int32 `json:"delay"`
	// Reach and CreativeReach are how far along the look the weapon hits; a mob uses Reach.
	Reach         behavior.Range[float32] `json:"reach"`
	CreativeReach behavior.Range[float32] `json:"creative_reach"`
	// HitboxMargin grows each target's box by half of it.
	HitboxMargin float32 `json:"hitbox_margin"`
	// DamageMultiplier and DamageModifier make the damage: floor(multiplier * relative speed
	// + modifier).
	DamageMultiplier float32 `json:"damage_multiplier"`
	DamageModifier   float32 `json:"damage_modifier"`
	// Damage, Knockback and Dismount are nil when the weapon has no such condition.
	Damage    *Condition `json:"damage_conditions"`
	Knockback *Condition `json:"knockback_conditions"`
	Dismount  *Condition `json:"dismount_conditions"`
}

// Items are the vanilla items' spear components.
type Items struct {
	// Kinetic is the charge, Piercing the stab, Swing the stab's sounds and Cooldown the wait after it.
	Kinetic  map[string]Weapon
	Piercing map[string]Piercing
	Swing    map[string]SwingSounds
	Cooldown map[string]Cooldown
}

// Load reads every vanilla item's minecraft:kinetic_weapon, minecraft:piercing_weapon,
// minecraft:swing_sounds and attack minecraft:cooldown.
func Load() (Items, error) {
	out := Items{Kinetic: map[string]Weapon{}, Piercing: map[string]Piercing{}, Swing: map[string]SwingSounds{}, Cooldown: map[string]Cooldown{}}
	defs, err := data.ItemDefinitions()
	if err != nil {
		return out, fmt.Errorf("spear: kinetic weapons: %w", err)
	}
	for name, raw := range defs {
		var def struct {
			Item struct {
				Components struct {
					Kinetic  *Weapon      `json:"minecraft:kinetic_weapon"`
					Piercing *Piercing    `json:"minecraft:piercing_weapon"`
					Swing    *SwingSounds `json:"minecraft:swing_sounds"`
					Cooldown *struct {
						Category string  `json:"category"`
						Duration float32 `json:"duration"`
						Type     string  `json:"type"`
					} `json:"minecraft:cooldown"`
				} `json:"components"`
			} `json:"minecraft:item"`
		}
		if err := json.Unmarshal(raw, &def); err != nil {
			return out, fmt.Errorf("spear: kinetic weapons: item %s: %w", name, err)
		}
		c := def.Item.Components
		if c.Piercing != nil {
			out.Piercing[name] = *c.Piercing
		}
		if c.Swing != nil {
			out.Swing[name] = *c.Swing
		}
		if cd := c.Cooldown; cd != nil && cd.Type == cooldownAttack {
			out.Cooldown[name] = Cooldown{Category: cd.Category, Ticks: int32(cd.Duration * ticksPerSecond)}
		}
		if c.Kinetic != nil {
			out.Kinetic[name] = *c.Kinetic
		}
	}
	return out, nil
}

// Piercing is an item's minecraft:piercing_weapon.
type Piercing struct {
	// Reach and CreativeReach are from how far to how far it hits, HitboxMargin what targets' boxes grow by.
	Reach         behavior.Range[float32] `json:"reach"`
	CreativeReach behavior.Range[float32] `json:"creative_reach"`
	HitboxMargin  float32                 `json:"hitbox_margin"`
}

// Cooldown is an item's minecraft:cooldown of type attack, in ticks.
type Cooldown struct {
	// Category is what waits together, Ticks how long.
	Category string
	Ticks    int32
}

// SwingSounds is an item's minecraft:swing_sounds.
type SwingSounds struct {
	// Miss and Hit are the level sounds of a stab at nothing and at a target.
	Miss string `json:"attack_miss"`
	Hit  string `json:"attack_hit"`
}
