package player_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestSavedAuxDamage reads items of an old world, whose wear is in the aux value.
func TestSavedAuxDamage(t *testing.T) {
	t.Parallel()
	_, host := playertest.OpenHost(t, nil)
	const anyAux = math.MaxInt16 // the aux value of a recipe that takes any
	for _, c := range []struct {
		name   string
		aux    int16
		tag    map[string]any
		meta   int16
		damage int32
	}{
		{itemname.IronPickaxe, 5, nil, 0, 5},
		{itemname.IronPickaxe, 5, map[string]any{nbtkey.Damage: int32(10)}, 5, 10},
		{itemname.IronPickaxe, 9000, nil, 0, 250},
		{itemname.IronPickaxe, anyAux, nil, 0, 0},
		{itemname.Arrow, 5, nil, 5, 0},
		{itemname.Arrow, anyAux, nil, 0, 0},
	} {
		m := map[string]any{nbtkey.Name: c.name, nbtkey.Count: uint8(1), nbtkey.Damage: c.aux}
		if c.tag != nil {
			m[nbtkey.Tag] = c.tag
		}
		if s := host.FromNBT(m); s.Meta != c.meta || s.Damage() != c.damage {
			t.Errorf("%s aux %d tag %v: aux %d damage %d, want %d and %d", c.name, c.aux, c.tag, s.Meta, s.Damage(), c.meta, c.damage)
		}
	}
}
