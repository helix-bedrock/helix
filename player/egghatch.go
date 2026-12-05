package player

import (
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Eggs, as BDS 1.26.60:
//
//   - the egg, the brown egg and the blue egg all throw minecraft:egg; the brown egg's
//     runs minecraft:spawn_warm on it and the blue egg's minecraft:spawn_cold, which set its
//     minecraft:climate_variant;
//   - on any hit, the projectile's spawn_chance: a random float at or under
//     first_spawn_chance hatches first_spawn_count, and then one at or under
//     second_spawn_chance makes that second_spawn_count instead; each is spawn_definition,
//     a baby (minecraft:entity_born) when spawn_baby, at the projectile, lifted to the top of
//     the collision box of the block it is in, facing its yaw; each then runs the on_spawn
//     events whose filters pass, with the projectile as "other";
//   - particle_on_hit's particle_item_name picks the item of its iconcrack particles by the
//     projectile's properties.

// The colour eggs and their climate variants.
const (
	nameBrownEgg = "minecraft:brown_egg"
	nameBlueEgg  = "minecraft:blue_egg"

	climateTemperate = "temperate"
	climateWarm      = "warm"
	climateCold      = "cold"

	// propClimate is the climate variant property egg filters test.
	propClimate = "minecraft:climate_variant"
	// testEnumProperty is the one filter test on_spawn and particle_item_name use in vanilla.
	testEnumProperty = "enum_property"
	// particleNameIconCrack is particle_on_hit's item crack particle.
	particleNameIconCrack = "iconcrack"
)

// eggClimate is the climate variant an egg item gives the egg it throws, empty for an item
// that is not an egg.
func eggClimate(item string) string {
	switch item {
	case nameEgg:
		return climateTemperate
	case nameBrownEgg:
		return climateWarm
	case nameBlueEgg:
		return climateCold
	}
	return ""
}

// SpawnChanceSpec is a projectile's spawn_chance: the mobs a hit hatches.
type SpawnChanceSpec struct {
	FirstChance, SecondChance float32
	FirstCount, SecondCount   int32
	Baby                      bool
	Definition                string
	OnSpawn                   []EnumEvent
}

// EnumEvent is an event run when a property of the projectile has a value (an on_spawn
// entry), or an item picked so (a particle_item_name entry), in Name.
type EnumEvent struct {
	Name, Property, Value string
}

// spawnChanceComponent is on_hit's spawn_chance as written.
type spawnChanceComponent struct {
	FirstChance  float32 `json:"first_spawn_chance"`
	FirstCount   int32   `json:"first_spawn_count"`
	SecondChance float32 `json:"second_spawn_chance"`
	SecondCount  int32   `json:"second_spawn_count"`
	Baby         bool    `json:"spawn_baby"`
	Definition   string  `json:"spawn_definition"`
	OnSpawn      []struct {
		Event   string       `json:"event"`
		Filters enumProperty `json:"filters"`
	} `json:"on_spawn"`
}

// enumProperty is an enum_property filter.
type enumProperty struct {
	Test   string `json:"test"`
	Domain string `json:"domain"`
	Value  string `json:"value"`
}

// spec is the component read. Filters other than enum_property are not read: an entry
// with one never runs.
func (c spawnChanceComponent) spec() *SpawnChanceSpec {
	s := &SpawnChanceSpec{
		FirstChance: c.FirstChance, FirstCount: c.FirstCount, SecondChance: c.SecondChance, SecondCount: c.SecondCount,
		Baby: c.Baby, Definition: c.Definition,
	}
	for _, o := range c.OnSpawn {
		if o.Filters.Test == testEnumProperty {
			s.OnSpawn = append(s.OnSpawn, EnumEvent{Name: o.Event, Property: o.Filters.Domain, Value: o.Filters.Value})
		}
	}
	return s
}

// particleItems reads particle_item_name.
func particleItems(m map[string]enumProperty) []EnumEvent {
	var out []EnumEvent
	for item, f := range m {
		if f.Test == testEnumProperty {
			out = append(out, EnumEvent{Name: item, Property: f.Domain, Value: f.Value})
		}
	}
	return out
}

// property is the projectile's value of an enum property: only an egg's climate variant
// is kept.
func (t *Projectile) property(name string) string {
	if name == propClimate {
		if t.climate == "" {
			return climateTemperate
		}
		return t.climate
	}
	return ""
}

// hatch is spawn_chance on a hit at pos.
func (t *Projectile) hatch(r *world.Region, pos mgl32.Vec3) {
	h := t.spec.Hatch
	if h == nil || h.Definition == "" {
		return
	}
	if h.FirstChance < rand.Float32() { //nolint:gosec // game randomness
		return
	}
	n := h.FirstCount
	if h.SecondChance >= rand.Float32() { //nolint:gosec // game randomness
		n = h.SecondCount
	}
	at := world.BlockAt(pos)
	if b, ok := r.Block(at, 0); ok {
		if lo, hi, has := boxBounds(t.s.boxesAt(r, at, b)); has && lo[1] < hi[1] {
			pos[1] = float32(at[1]) + hi[1]
		}
	}
	method := definition.InitSpawned
	if h.Baby {
		method = definition.InitBorn
	}
	for range n {
		o, ok := t.s.newMob(h.Definition, pos, t.rot.Yaw, method, "")
		if !ok || !o.spawn(r, SpawnHatch) {
			continue
		}
		for _, e := range h.OnSpawn {
			if t.property(e.Property) == e.Value {
				o.m.RunEvent(e.Name)
			}
		}
	}
}

// crackItem is the item of the projectile's iconcrack particles: the first of
// particle_item_name whose filter passes, else the item named as the projectile.
func (t *Projectile) crackItem() string {
	for _, p := range t.spec.ParticleItems {
		if t.property(p.Property) == p.Value {
			return p.Name
		}
	}
	return t.spec.ID
}

// crackParticles are iconcrack particles of the projectile's item at pos.
func (t *Projectile) crackParticles(r *world.Region, pos mgl32.Vec3) {
	name := t.crackItem()
	if !strings.HasPrefix(name, "minecraft:") {
		name = "minecraft:" + name
	}
	it, ok := t.s.reg.Items.ByName(name)
	if !ok {
		return
	}
	for range t.spec.ParticleCount {
		levelEvent(r, world.BlockAt(pos), pos, packet.LevelEventParticleGenericSpawn, int32(it.ID)<<16|particleIconCrack)
	}
}

// entityProperties are the projectile's client_sync properties for its AddActor: an egg's
// climate variant shows the brown or blue egg; others keep their defaults.
func (t *Projectile) entityProperties() protocol.EntityProperties {
	var out protocol.EntityProperties
	def, ok := t.s.mobs.Definition(t.spec.ID)
	if !ok {
		return out
	}
	var i uint32
	for _, p := range def.Description.Properties {
		if !p.ClientSync {
			continue
		}
		if p.Type == definition.PropertyEnum {
			v := t.property(p.Name)
			if v == "" {
				v = p.Default.String
			}
			out.IntegerProperties = append(out.IntegerProperties, protocol.IntegerEntityProperty{Index: i, Value: int32(max(slices.Index(p.Values, v), 0))}) //nolint:gosec // few values
		}
		i++
	}
	return out
}
