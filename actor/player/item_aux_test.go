package player

import (
	"testing"

	"github.com/helix-bedrock/world/nbtkey"
)

// TestSavedAuxDamage reads items of an old world, whose wear is in the aux value.
func TestSavedAuxDamage(t *testing.T) {
	for _, c := range []struct {
		name   string
		aux    int16
		tag    map[string]any
		meta   int16
		damage int32
	}{
		{"minecraft:iron_pickaxe", 5, nil, 0, 5},
		{"minecraft:iron_pickaxe", 5, map[string]any{nbtkey.Damage: int32(10)}, 5, 10},
		{"minecraft:iron_pickaxe", 9000, nil, 0, 250},
		{"minecraft:iron_pickaxe", anyAux, nil, 0, 0},
		{"minecraft:arrow", 5, nil, 5, 0},
		{"minecraft:arrow", anyAux, nil, 0, 0},
	} {
		m := map[string]any{nbtkey.Name: c.name, nbtkey.Count: uint8(1), nbtkey.Damage: c.aux}
		if c.tag != nil {
			m[nbtkey.Tag] = c.tag
		}
		if s := itemFromNBT(m); s.Meta != c.meta || itemDamage(s) != c.damage {
			t.Errorf("%s aux %d tag %v: aux %d damage %d, want %d and %d", c.name, c.aux, c.tag, s.Meta, itemDamage(s), c.meta, c.damage)
		}
	}
}
