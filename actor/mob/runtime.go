package mob

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/helix-bedrock/helix-data/data"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol/packet"
)

// Runtime is what every mob of a server shares: the block tables, the engine's answers and
// the goal registry. Runs: read from any region once built.
type Runtime struct {
	Blocks *Blocks
	Env    Env
	// Goals maps goal components to factories; vanilla's by default.
	Goals *component.Registry
	// Villages is the village system dwellers belong to, nil for none (dweller.go).
	Villages Villages
	// Walk is the blocks the walk target scores look for (behavior.WalkTarget);
	// BDS's by default. Set it before mobs tick.
	Walk behavior.WalkBlocks
	// ItemRules answers the item components' item questions (items.go); nil gives mobs no
	// item components. Set it before mobs tick.
	ItemRules behavior.ItemRules
	// Scores answers Molang's query.scoreboard: the score an entity, by unique ID, has in
	// an objective, ok false when it has none. nil answers 0 for every query. Set it
	// before mobs tick; it is called from region goroutines.
	Scores func(objective string, uniqueID int64) (score int32, ok bool)
	// Log is where the runtime logs definitions it cannot run.
	Log *slog.Logger
	// parser reads definitions; parsed definitions are cached by type.
	parser *definition.Parser
	defs   map[string]*definition.Definition `image:"-"`
	// sounds are the level sound events' numbers by name.
	sounds map[string]int
}

// NewRuntime returns a runtime with vanilla's goals.
func NewRuntime(b *Blocks, env Env, log *slog.Logger) *Runtime {
	rt := &Runtime{Blocks: b, Env: env, Goals: component.Vanilla(), Walk: behavior.DefaultWalkBlocks(), Log: log, parser: definition.NewParser(), defs: map[string]*definition.Definition{}, sounds: map[string]int{}}
	if order, err := data.ReadGoalOrder(); err != nil {
		log.Warn("mob goal order", "err", err)
	} else {
		rt.Goals.SetOrder(order)
		rt.parser.ComponentRank = rt.Goals.Rank
	}
	for n := range packet.SoundEventCount {
		if name := packet.SoundEventName(n); name != "" {
			rt.sounds[name] = n
		}
	}
	return rt
}

// SoundName is the name of a level sound event number, "" for none.
func SoundName(n int) string {
	if n == behavior.NoSound {
		return ""
	}
	return packet.SoundEventName(n)
}

// soundNumber is the number of a level sound event the engine plays itself.
func soundNumber(name string) int {
	if n, ok := packet.SoundEventNumber(name); ok {
		return n
	}
	return behavior.NoSound
}

// SoundKnown reports whether name is a level sound event. BDS reads a definition's sound
// names into these numbers, so a name that is not one plays nothing.
func SoundKnown(name string) bool {
	_, ok := packet.SoundEventNumber(name)
	return ok
}

// Parse reads and caches the definition of an entity type. Call it at boot for every type,
// so regions only read the cache.
func (rt *Runtime) Parse(typ string, raw json.RawMessage) error {
	def, warnings, err := rt.parser.Parse(raw)
	if err != nil {
		return fmt.Errorf("mob: parse %s: %w", typ, err)
	}
	if err := addClassGoals(typ, def); err != nil {
		return err
	}
	for _, w := range warnings {
		rt.Log.Debug("entity definition", "type", typ, "warning", w)
	}
	rt.defs[typ] = def
	return nil
}

// Definition is typ's parsed definition.
func (rt *Runtime) Definition(typ string) (*definition.Definition, bool) {
	d, ok := rt.defs[typ]
	return d, ok
}

// Has reports a parsed definition for typ.
func (rt *Runtime) Has(typ string) bool { _, ok := rt.defs[typ]; return ok }

// ArmorHooks is what an engine that knows the mob's armour implements on its Hooks. As in BDS the armour takes
// its share of the whole hit, and the hurt time counts what is left of that.
type ArmorHooks interface {
	// TakesWhole reports that something the mob wears took the whole hit (a wolf's armour).
	TakesWhole(m *Mob, amount float32, cause int) bool
	// Reduced is what armour, protection enchantments and Resistance leave of damage amount of cause from by.
	Reduced(m *Mob, amount float32, cause int, by behavior.ID) float32
	// Took wears the armour by a hit of amount that counted, and lets absorption take its share of the left that
	// is to come off the mob's health.
	Took(m *Mob, amount, left float32, cause int) (dealt, absorbed float32)
}

// DepthStriderHooks is what an engine whose mobs wear enchanted boots implements on its
// Hooks: the Depth Strider level of the boots the mob wears, 0 for none. It is asked each
// tick the mob was in water, before it moves.
type DepthStriderHooks interface {
	DepthStrider(m *Mob) int32
}

// HurtingHooks is what an engine that lets others refuse or change a mob's hurts implements on
// its Hooks: the damage amount of cause from by the mob takes once its damage sensors and its
// hurt time let the hurt through, before the hurt time starts and the armour takes its share;
// false for none.
type HurtingHooks interface {
	Hurting(m *Mob, amount float32, cause int, by behavior.ID) (float32, bool)
}

// DamageHooks answer whether an item has taken damage: the engine keeps item damage in the
// stack's Data, which the mob never reads. has_damaged_equipment asks it.
type DamageHooks interface {
	ItemDamaged(it behavior.Item) bool
}

// EnchantHooks answer whether an item has an enchantment, by its name with or without the
// namespace: like damage, enchantments are in the stack's Data. The filter tests about enchanted
// equipment ask it.
type EnchantHooks interface {
	ItemEnchanted(it behavior.Item, enchantment string) bool
}

// Hooks are what the engine does for one mob: its packets and its effects on others. They
// run on the region's goroutine, never while mobs think.
type Hooks interface {
	// Attack is a melee hit on the entity with the ID; it reports a hit and whether the
	// entity died. It runs in the mob's Apply.
	Attack(m *Mob, target behavior.ID) (hit, killed bool)
	// Swing swings the mob's arm for those who see it.
	Swing(m *Mob)
	// Sound plays a level sound event at p.
	Sound(m *Mob, name string, p behavior.Vec3)
	// FlagsChanged tells those who see the mob that its actor flags or air changed.
	FlagsChanged(m *Mob)
	// Shoot fires the projectile def (aux value aux) at the target as minecraft:shooter
	// does, at power when above 0, playing sound (a level sound event, NoSound for none).
	Shoot(m *Mob, target behavior.ID, def string, aux int32, power float32, sound int)
	// ActorEvent sends an actor event about the mob.
	ActorEvent(m *Mob, id int, data int32)
	// Hurt hurts the mob through the engine's hurt (its packets included) with no attacker.
	Hurt(m *Mob, amount float32, cause int)
	// Born makes the baby of a mating beside the parent m (as BDS's breeding
	// does) and returns it as the mob runtime sees it, nil when
	// none was made. It runs in m's Apply.
	Born(m *Mob, b state.Birth) behavior.Actor
	// Experience drops experience orbs worth amount at the mob.
	Experience(m *Mob, amount int32)
	// Ignite sets the entity with the ID on fire for at least seconds: a melee hit's
	// can_spread_on_fire. It runs in the mob's Apply.
	Ignite(m *Mob, target behavior.ID, seconds int32)
	// LeashDropped is the mob's leash coming off; dropLead drops a lead
	// item at the mob.
	LeashDropped(m *Mob, dropLead bool)
}
