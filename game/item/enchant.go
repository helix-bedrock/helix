package item

import (
	"maps"

	"github.com/helix-bedrock/world/nbtkey"
)

// Enchant is an enchantment and its level on an item.
type Enchant struct {
	ID    int16
	Level int16
}

// EachEnchant calls fn for each enchantment saved on s.
func (s Stack) EachEnchant(fn func(id, level int16)) {
	for _, e := range Compounds(s.Tag[nbtkey.Ench]) {
		id, _ := e[nbtkey.ID].(int16)
		lvl, _ := e[nbtkey.EnchLevel].(int16)
		fn(id, lvl)
	}
}

// EnchantLevel is the level of the first enchantment id on s, ok false without it.
func (s Stack) EnchantLevel(id int16) (int16, bool) {
	l, _ := Unpacked(s.Tag[nbtkey.Ench]).([]any)
	for _, x := range l {
		e, ok := x.(map[string]any)
		if !ok {
			continue
		}
		if v, _ := e[nbtkey.ID].(int16); v == id {
			lvl, _ := e[nbtkey.EnchLevel].(int16)
			return lvl, true
		}
	}
	return 0, false
}

// HasEnchant reports whether the item has an enchantment, read from the
// "ench" list BDS saves.
func (s Stack) HasEnchant(id int16) bool {
	_, ok := s.EnchantLevel(id)
	return ok
}

// Enchants returns the enchantments saved on the item, in the order it saves them.
func (s Stack) Enchants() []Enchant {
	var out []Enchant
	s.EachEnchant(func(id, level int16) { out = append(out, Enchant{ID: id, Level: level}) })
	return out
}

// WithEnchant returns the item with an enchantment at level, whatever the rules say:
// level replaces one already there. Use Host.AddEnchant for the rules.
func (s Stack) WithEnchant(id, level int16) Stack {
	list := s.WithoutEnchant(id).Enchants()
	return s.WithEnchants(append(list, Enchant{ID: id, Level: level}))
}

// WithoutEnchant returns the item without an enchantment.
func (s Stack) WithoutEnchant(id int16) Stack {
	var kept []Enchant
	for _, v := range s.Enchants() {
		if v.ID != id {
			kept = append(kept, v)
		}
	}
	return s.WithEnchants(kept)
}

// WithEnchants returns the stack with only the enchantments of lists, one list after the
// other, on a Tag of its own.
func (s Stack) WithEnchants(lists ...[]Enchant) Stack {
	tag := maps.Clone(s.Tag)
	if tag == nil {
		tag = map[string]any{}
	}
	var saved []any
	for _, list := range lists {
		for _, v := range list {
			saved = append(saved, map[string]any{nbtkey.ID: v.ID, nbtkey.EnchLevel: v.Level})
		}
	}
	if len(saved) == 0 {
		delete(tag, nbtkey.Ench)
	} else {
		tag[nbtkey.Ench] = saved
	}
	s.Tag = tag
	return s
}
