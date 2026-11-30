package mob

import (
	"encoding/json"
	"sort"

	"github.com/helix-bedrock/entity/definition"
)

// What a baby takes from its parents, by the mother's (the mob that mated) minecraft:offspring:
//
//   - property_inheritance: each named property is copied from one parent, picked at random;
//   - combine_parent_colors: the parents' colours (actor data 3) mixed as vanilla's two-dye
//     crafting recipes mix them, else one parent's colour, picked at random.
//
// Neither rule is confirmed against BDS's code yet: the parent pick and the mix are written
// from the component's fields and vanilla's recipes (helix-data vanilla/recipes).

const componentOffspring = "minecraft:offspring"

// offspringRules is the part of minecraft:offspring read here.
type offspringRules struct {
	Inherit       map[string]json.RawMessage `json:"property_inheritance"`
	CombineColors bool                       `json:"combine_parent_colors"`
}

// colorMix is a pair of colours (white 0 to black 15) and what vanilla's crafting makes of
// the two dyes, from vanilla's two-dye recipes.
type colorMix struct{ a, b, out int32 }

// colorMixes are those recipes, by colour index.
var colorMixes = [...]colorMix{
	{11, 13, 9},  // blue + green = cyan
	{15, 0, 7},   // black + white = gray
	{11, 0, 3},   // blue + white = light blue
	{7, 0, 8},    // gray + white = light gray
	{13, 0, 5},   // green + white = lime
	{10, 6, 2},   // purple + pink = magenta
	{14, 4, 1},   // red + yellow = orange
	{14, 0, 6},   // red + white = pink
	{11, 14, 10}, // blue + red = purple
}

// mixColors is two parents' colours mixed: the recipe's colour, else one of them at random.
func mixColors(a, b int32, pickA bool) int32 {
	for _, m := range colorMixes {
		if m.a == a && m.b == b || m.a == b && m.b == a {
			return m.out
		}
	}
	if a == b || pickA {
		return a
	}
	return b
}

// Properties are the mob's definition's properties and their values, in the same order; the
// values are nil before the mob's components are first read. Both are the mob's own: read
// them, never keep or change them.
func (m *Mob) Properties() ([]definition.Property, []definition.Value) {
	return m.inst.Definition().Description.Properties, m.inst.PropertyValues()
}

// SetProperty queues a property value, applied when the mob's components are next read, as
// set_property does. False if the mob has no such property or the value does not fit it.
func (m *Mob) SetProperty(name string, v definition.Value) bool { return m.inst.SetProperty(name, v) }

// inherit gives baby what it takes from the mob and its partner.
func (m *Mob) inherit(partner, baby *Mob) {
	raw, ok := m.inst.Components()[componentOffspring]
	if !ok {
		return
	}
	var o offspringRules
	if json.Unmarshal(raw, &o) != nil {
		return
	}
	names := make([]string, 0, len(o.Inherit))
	for name := range o.Inherit {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		from := m
		if m.NextFloat() >= 0.5 {
			from = partner
		}
		if v, ok := from.inst.Property(name); ok {
			baby.SetProperty(name, v)
		}
	}
	if o.CombineColors {
		baby.RestoreColor(mixColors(m.Color(), partner.Color(), m.NextFloat() < 0.5))
	}
}
