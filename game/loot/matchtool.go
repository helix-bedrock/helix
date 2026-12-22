package loot

import (
	"encoding/json"
	"math"
	"slices"
)

// Tool is the item a roll was made with, which match_tool asks about.
type Tool struct {
	// Name is the item's full name; Count how many there are.
	Name  string
	Count int32
	// Durability is the item's maximum damage plus one, less the damage it has: 1 for an
	// item that does not wear.
	Durability int32
	// Enchants are its enchantments by name, without a namespace, and level.
	Enchants []Enchant
	// HasTag answers whether the item has a tag; nil answers that it has none.
	HasTag func(tag string) bool
}

// toolCondition is what match_tool asks of the tool; a part left out asks nothing.
type toolCondition struct {
	Item         string        `json:"item"`
	Count        toolRange     `json:"count"`
	Durability   toolRange     `json:"durability"`
	Enchantments []toolEnchant `json:"enchantments"`
	Any          []string      `json:"minecraft:match_tool_filter_any"`
	All          []string      `json:"minecraft:match_tool_filter_all"`
	None         []string      `json:"minecraft:match_tool_filter_none"`
}

// toolEnchant is an enchantment the tool needs, at a level in the range; any enchantment
// without a name.
type toolEnchant struct {
	Enchantment string    `json:"enchantment"`
	Levels      toolRange `json:"levels"`
}

// toolRange is a number, [min, max] or {range_min, range_max}; its zero value holds every
// number.
type toolRange struct {
	set      bool
	min, max int32
}

// UnmarshalJSON reads any of the three forms. A range the wrong way round is turned round.
func (r *toolRange) UnmarshalJSON(b []byte) error {
	r.set, r.min, r.max = true, math.MinInt32, math.MaxInt32
	var n float64
	if json.Unmarshal(b, &n) == nil {
		r.min = int32(n)
		r.max = r.min
		return nil
	}
	var a []int32
	if json.Unmarshal(b, &a) == nil {
		if len(a) == 2 {
			r.min, r.max = min(a[0], a[1]), max(a[0], a[1])
		}
		return nil
	}
	var o struct {
		Min *int32 `json:"range_min"`
		Max *int32 `json:"range_max"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	if o.Min != nil {
		r.min = *o.Min
	}
	if o.Max != nil {
		r.max = *o.Max
	}
	if r.min > r.max {
		r.min, r.max = r.max, r.min
	}
	return nil
}

// holds reports whether n is in the range.
func (r toolRange) holds(n int32) bool { return !r.set || n >= r.min && n <= r.max }

// matches reports whether the tool is what the condition asks for. No tool never is.
func (k *toolCondition) matches(t *Tool) bool {
	if t == nil || t.Count <= 0 || t.Name == "" {
		return false
	}
	if k.Item != "" && k.Item != t.Name || !k.Count.holds(t.Count) || !k.Durability.holds(t.Durability) {
		return false
	}
	for _, want := range k.Enchantments {
		if !slices.ContainsFunc(t.Enchants, func(e Enchant) bool {
			return (want.Enchantment == "" || want.Enchantment == e.ID) && want.Levels.holds(e.Level)
		}) {
			return false
		}
	}
	tagged := func(tag string) bool { return t.HasTag != nil && t.HasTag(tag) }
	untagged := func(tag string) bool { return !tagged(tag) }
	return (len(k.Any) == 0 || slices.ContainsFunc(k.Any, tagged)) &&
		!slices.ContainsFunc(k.All, untagged) && !slices.ContainsFunc(k.None, tagged)
}
