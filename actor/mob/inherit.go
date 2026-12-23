package mob

import (
	"encoding/json"
	"slices"
	"sort"

	"github.com/helix-bedrock/entity/componentname"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
)

// What a baby takes from its parents, by the mother's (the mob that mated) minecraft:offspring:
//
//   - property_inheritance: each named property is copied from one parent, picked at random
//     (not confirmed against BDS);
//   - then, as BDS 1.26.60's mating: the variant, mark variant and colour each come from a
//     parent picked by a coin flip unless mutation_factor's chance for it hits. A hit on the
//     variant or mark variant draws from mutation_strategy "random"'s interval [min, max)
//     instead, else keeps the baby's own. The colour is the parents' mix
//     (combine_parent_colors, by vanilla's two-dye recipes) or the coin flip's parent;
//   - deny_parents_variant: when both parents share a variant, its chance gives the baby
//     another one from [min_variant, max_variant].
//
// Then, with minecraft:strength, the baby's strength comes from a parent (inheritStrength),
// and its rolled attributes blend its parents' (inheritAttributes).

// offspringRules is the part of minecraft:offspring read here.
type offspringRules struct {
	Inherit       map[string]json.RawMessage `json:"property_inheritance"`
	CombineColors bool                       `json:"combine_parent_colors"`
	Mutation      struct {
		Variant      float32 `json:"variant"`
		ExtraVariant float32 `json:"extra_variant"`
		Color        float32 `json:"color"`
	} `json:"mutation_factor"`
	Strategy     string   `json:"mutation_strategy"`
	VariantRange [2]int32 `json:"random_variant_mutation_interval"`
	ExtraRange   [2]int32 `json:"random_extra_variant_mutation_interval"`
	Deny         *struct {
		Chance float32 `json:"chance"`
		Min    int32   `json:"min_variant"`
		Max    int32   `json:"max_variant"`
	} `json:"deny_parents_variant"`
}

// mutationRandom is mutation_strategy's value that draws a mutated variant from its interval.
const mutationRandom = "random"

// keeps is BDS's chance test for "no mutation": never at 1 or more, always below 0 (no
// draw), else a draw above the chance.
func keeps(r *Random, chance float32) bool {
	if chance >= 1 {
		return false
	}
	if chance <= -1.0/(1<<23) {
		return true
	}
	return r.NextFloat() > chance
}

// fromInterval is a draw in [lo, hi): lo when the interval holds one value or none.
func fromInterval(r *Random, lo, hi int32) int32 {
	if lo < hi-1 {
		lo += r.NextInt(hi - lo)
	}
	return lo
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

// mixColors is the baby's colour from the mob's (a) and its partner's (b): with combine, the
// recipe's colour when there is one; else a on a coin flip, b otherwise.
func mixColors(a, b int32, combine bool, r *Random) int32 {
	if combine {
		for _, m := range colorMixes {
			if m.a == a && m.b == b || m.a == b && m.b == a {
				return m.out
			}
		}
	}
	if r.NextBool() {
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

// InheritAlone gives a spawn egg's baby what it takes from the mob, its only parent. Runs: the
// mob's region, outside its think.
func (m *Mob) InheritAlone(baby *Mob) { m.inherit(m, baby) }

// inherit gives baby what it takes from the mob and its partner.
func (m *Mob) inherit(partner, baby *Mob) {
	m.inheritOffspring(partner, baby)
	m.inheritStrength(partner, baby)
	m.inheritAttributes(partner, baby)
	baby.parents = &[2]*state.Genetics{m.genetics().Clone(), partner.genetics().Clone()}
}

// genetics is minecraft:genetics, nil without it.
func (m *Mob) genetics() *state.Genetics {
	if m.states == nil {
		return nil
	}
	return m.states.Genetics
}

// inheritAttributes queues BDS 1.26.60's attribute blend on the baby when the mob's
// breeding blends attributes (blend_attributes, on by default): each rolled attribute takes
// the parents' values, parent-centric when minecraft:offspring lists it
// (parent_centric_attribute_blending), and blends them into its first roll.
func (m *Mob) inheritAttributes(partner, baby *Mob) {
	if m.states == nil || m.states.Breedable == nil || !m.states.Breedable.Config().BlendAttributes {
		return
	}
	var o struct {
		Blend []string `json:"parent_centric_attribute_blending"`
	}
	if raw, ok := m.inst.Components()[componentname.Offspring]; ok {
		_ = json.Unmarshal(raw, &o) // a bad list blends nothing parent-centric
	}
	for k := range rollCount {
		a, hasA := m.attrValue(k)
		b, hasB := partner.attrValue(k)
		if !hasA && !hasB {
			continue
		}
		baby.blends[k] = attrBlend{on: true, ranged: slices.Contains(o.Blend, rollName(k)), a: a, b: b, hasA: hasA, hasB: hasB}
	}
}

// strengthMutation is the chance a baby gets one more strength than its parent.
const strengthMutation = 0.03

// inheritStrength is BDS 1.26.60's mating step for minecraft:strength (llamas): a coin flip
// picks the mob or its partner, the baby takes its maximum, then its strength plus one at a
// 3% chance, capped at that maximum. Parents without the strength actor data pass none on.
func (m *Mob) inheritStrength(partner, baby *Mob) {
	r := m.v.rnd
	if r == nil {
		return
	}
	if _, ok := m.IntData(dataStrengthMax); !ok {
		return
	}
	from := m.pick(r, partner)
	hi := from.intData(dataStrengthMax)
	baby.RestoreIntData(dataStrengthMax, hi)
	s := from.intData(dataStrength)
	if r.NextFloat() < strengthMutation {
		s++
	}
	baby.RestoreIntData(dataStrength, min(s, hi))
}

// inheritOffspring is minecraft:offspring's part of inherit.
func (m *Mob) inheritOffspring(partner, baby *Mob) {
	raw, ok := m.inst.Components()[componentname.Offspring]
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
	r := m.v.rnd
	if r == nil {
		return
	}
	random := o.Strategy == mutationRandom
	if keeps(r, o.Mutation.Variant) {
		baby.RestoreIntData(state.DataVariant, m.pick(r, partner).Variant())
	} else if random {
		baby.RestoreIntData(state.DataVariant, fromInterval(r, o.VariantRange[0], o.VariantRange[1]))
	}
	if keeps(r, o.Mutation.ExtraVariant) {
		baby.RestoreIntData(state.DataMarkVariant, m.pick(r, partner).MarkVariant())
	} else if random {
		baby.RestoreIntData(state.DataMarkVariant, fromInterval(r, o.ExtraRange[0], o.ExtraRange[1]))
	}
	if keeps(r, o.Mutation.Color) {
		baby.RestoreColor(mixColors(m.Color()&0xf, partner.Color()&0xf, o.CombineColors, r))
	}
	if d := o.Deny; d != nil && m.Variant() == partner.Variant() && r.NextFloat() < d.Chance {
		baby.denyVariant(r, m.Variant(), d.Min, d.Max)
	}
}

// pick is the mob or its partner by a coin flip, the mob on heads.
func (m *Mob) pick(r *Random, partner *Mob) *Mob {
	if r.NextBool() {
		return m
	}
	return partner
}

// denyVariant gives the baby a variant in [lo, hi] other than the parents' own.
func (m *Mob) denyVariant(r *Random, parents, lo, hi int32) {
	var buf [16]int32
	others := buf[:0]
	for v := lo; v <= hi; v++ {
		if v != parents {
			others = append(others, v)
		}
	}
	if len(others) == 0 {
		return
	}
	m.RestoreIntData(state.DataVariant, others[r.NextInt(int32(len(others)))]) //nolint:gosec // a short list
}
