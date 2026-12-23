package loot_test

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix/game/loot"
)

// TestFishingLuck rolls the fishing table with no luck and with Luck of the Sea III. Each
// entry's weight is weight + quality x luck, rounded down: fish 85-1L, junk 10-2L, treasure
// 5+2L. With luck 0 that is 5% treasure and 10% junk; with luck 3 it is 11/97 treasure and
// 4/97 junk.
func TestFishingLuck(t *testing.T) {
	tables, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	treasure := map[string]bool{
		"minecraft:nautilus_shell": true, "minecraft:name_tag": true, "minecraft:saddle": true,
		"minecraft:bow": true, "minecraft:book": true, "minecraft:enchanted_book": true,
	}
	fish := map[string]bool{"minecraft:fish": true, "minecraft:cod": true, "minecraft:salmon": true, "minecraft:clownfish": true, "minecraft:tropical_fish": true, "minecraft:pufferfish": true}
	const n = 20000
	r := testRandom{rand.New(rand.NewPCG(3, 4))}
	for _, c := range []struct {
		luck            float32
		treasure, catch float64
	}{{0, 0.05, 0.85}, {3, 11.0 / 97, 82.0 / 97}} {
		var tr, fi int
		var dst []loot.Drop
		for range n {
			dst = tables.Roll("loot_tables/gameplay/fishing.json", &loot.EntityContext{Random: r, Luck: c.luck}, dst[:0])
			for _, d := range dst {
				switch {
				case treasure[d.Name]:
					tr++
				case fish[d.Name]:
					fi++
				}
			}
		}
		// A fishing rod is junk and treasure both, so treasure is read without it: its share of
		// the treasure table is 5 of 31.
		gotT, gotF := float64(tr)/n/(26.0/31), float64(fi)/n
		if d := gotT - c.treasure; d > 0.01 || d < -0.01 {
			t.Errorf("luck %v: treasure %.4f, want %.4f", c.luck, gotT, c.treasure)
		}
		if d := gotF - c.catch; d > 0.015 || d < -0.015 {
			t.Errorf("luck %v: fish %.4f, want %.4f", c.luck, gotF, c.catch)
		}
	}
}
