package player

import (
	"encoding/json"
	"fmt"
)

// exhaustionValues are how much exhaustion each action costs, as the
// player definition's minecraft:exhaustion_values gives them.
type exhaustionValues struct {
	Heal       float32 `json:"heal"`
	Jump       float32 `json:"jump"`
	SprintJump float32 `json:"sprint_jump"`
	Mine       float32 `json:"mine"`
	Attack     float32 `json:"attack"`
	Damage     float32 `json:"damage"`
	Walk       float32 `json:"walk"`
	Sprint     float32 `json:"sprint"`
	Swim       float32 `json:"swim"`
	Lunge      float32 `json:"lunge"`
}

// exhaustionStep is the exhaustion that burns one point of saturation or
// hunger.
const exhaustionStep = 4

// Food is a player's hunger, saturation and exhaustion.
type Food struct {
	Hunger, Saturation, Exhaustion float32
}

// Food returns the player's hunger, saturation and exhaustion. Runs: the
// player's region.
func (p *Player) Food() Food {
	a := &p.attributes
	return Food{Hunger: a.get(attrHunger), Saturation: a.get(attrSaturation), Exhaustion: a.get(attrExhaustion)}
}

// SetFood sets the player's hunger, saturation and exhaustion, each
// clamped to its range (hunger's top is TuneMaxHunger), and tells the player. Runs: the player's region.
func (p *Player) SetFood(f Food) {
	p.setAttributes(attrHunger, f.Hunger, attrSaturation, f.Saturation, attrExhaustion, f.Exhaustion)
}

// vanillaExhaust is BDS's causeFoodExhaustion and its exhaustion and
// hunger attribute delegates: the amount is added (up to the attribute's
// maximum); at 4 or more, 4 is taken off and one point burns, from
// saturation while there is any, else from hunger unless the difficulty is
// peaceful. Nothing burns in creative or spectator.
func vanillaExhaust(p *Player, amount float32) {
	if amount <= 0 || p.creative() {
		return
	}
	f := p.Food()
	f.Exhaustion = min(f.Exhaustion+amount*p.Tuning(TuneExhaustScale), playerAttributes[attrExhaustion].max)
	p.burnFood(&f)
	p.SetFood(f)
}

// burnFood burns one point for f's exhaustion if that is enough for one, and reports whether it was.
func (p *Player) burnFood(f *Food) bool {
	step := p.Tuning(TuneExhaustStep)
	if f.Exhaustion < step {
		return false
	}
	f.Exhaustion -= step
	switch {
	case p.invulnerable():
	case f.Saturation > 0:
		f.Saturation = max(f.Saturation-p.Tuning(TuneBurnSaturation), 0)
	case p.s.Difficulty() != DifficultyPeaceful:
		f.Hunger = p.hungerTo(f.Hunger, max(f.Hunger-p.Tuning(TuneBurnHunger), 0), FoodBurnt)
	}
	return true
}

// The difficulties, as level.dat numbers them.
const (
	// DifficultyPeaceful has no monsters and no hunger. The others let monsters hurt more and more.
	DifficultyPeaceful = 0
	DifficultyEasy     = 1
	DifficultyNormal   = 2
	DifficultyHard     = 3
)

// Numbers of BDS 1.26.60's hunger.
const (
	// foodTimerEnd is the tick at which regaining health or starving acts.
	foodTimerEnd = 80
	// regenHunger is the hunger from which health comes back.
	regenHunger = 18
	// starveDamage is what starving deals; starveEasyFloor and starveNormalFloor
	// are the health it stops at on easy and normal.
	starveDamage      = 1
	starveEasyFloor   = 10
	starveNormalFloor = 2
	// peacefulHungerEvery and peacefulHealthEvery are how often peaceful gives them
	// back.
	peacefulHungerEvery = 10
	peacefulHealthEvery = 20
)

// foodState is BDS's hunger timers.
type foodState struct {
	timer, count int32
}

// vanillaFoodTick is BDS's hunger attribute tick and the health attribute's peaceful
// regeneration: peaceful gives hunger and health back, a nearly full player regains
// health at the cost of exhaustion, and an empty one starves to the difficulty's limit.
// Nothing in creative or spectator.
func vanillaFoodTick(p *Player) {
	if p.invulnerable() {
		return
	}
	// What is left of an exhaustion of more than one step burns a point each tick: measured on BDS 1.26.70.
	if f := p.Food(); p.burnFood(&f) {
		p.SetFood(f)
	}
	rules, st := p.s.rules(), &p.food
	st.count++
	health, hunger := p.Health(), p.attributes.get(attrHunger)
	maxHealth := p.attributes.maximum(attrHealth)
	peaceful := p.s.Difficulty() == DifficultyPeaceful
	if peaceful && everyTicks(st.count, p.Tuning(TunePeacefulHungerEvery)) {
		to := min(hunger+p.Tuning(TunePeacefulHungerAmount), p.attributes.maximum(attrHunger))
		p.setAttributes(attrHunger, p.hungerTo(hunger, to, FoodPeaceful))
	}
	if peaceful && rules.NaturalRegeneration && everyTicks(st.count, p.Tuning(TunePeacefulHealthEvery)) {
		p.heal(p.Tuning(TunePeacefulHealthAmount), HealPeaceful)
	}
	sys := p.s.game.sys
	switch {
	case hunger >= p.Tuning(TuneRegenHunger) && rules.NaturalRegeneration && health > 0 && health < maxHealth:
		st.timer++
		if timerDone(st.timer, p.Tuning(TuneRegenEvery)) {
			st.timer = 0
			if p.heal(p.Tuning(TuneRegenAmount), HealFood) {
				sys.Exhaust(p, p.Tuning(TuneExhaustHeal))
			}
		}
	case hunger <= 0:
		st.timer++
		if timerDone(st.timer, p.Tuning(TuneStarveEvery)) {
			st.timer = 0
			if p.s.Difficulty() == DifficultyHard || health > p.Tuning(TuneStarveFloorEasy) || p.s.Difficulty() == DifficultyNormal && health >= p.Tuning(TuneStarveFloorNormal) {
				sys.Hurt(p, p.Tuning(TuneStarveDamage), DamageSource{Cause: DamageStarve})
			}
		}
	default:
		st.timer = 0
	}
}

// vanillaExhaustionValues reads the player definition's exhaustion values.
func vanillaExhaustionValues() (exhaustionValues, error) {
	var v exhaustionValues
	raw, err := playerDefinition()
	if err != nil {
		return v, err
	}
	var def struct {
		Entity struct {
			Components struct {
				Values *exhaustionValues `json:"minecraft:exhaustion_values"`
			} `json:"components"`
		} `json:"minecraft:entity"`
	}
	if err := json.Unmarshal(raw, &def); err != nil {
		return v, fmt.Errorf("player: exhaustion values: %w", err)
	}
	if def.Entity.Components.Values == nil {
		return v, fmt.Errorf("player: exhaustion values: none in the player definition")
	}
	return *def.Entity.Components.Values, nil
}
