package loot_test

import (
	"math/rand/v2"
	"testing"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/loot"
)

type testRandom struct{ r *rand.Rand }

func (t testRandom) Intn(n int32) int32 { return t.r.Int32N(n) }
func (t testRandom) Float() float32     { return t.r.Float32() }

func TestEntityTables(t *testing.T) {
	tb, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	c := &loot.EntityContext{Random: testRandom{rand.New(rand.NewPCG(1, 2))}, Difficulty: 3, Special: 1, KillerPlayer: true}
	bows := 0
	for range 50 {
		for _, d := range tb.Roll("loot_tables/entities/skeleton_gear.json", c, nil) {
			if d.Name == itemname.Bow {
				bows++
			}
		}
	}
	if bows != 50 {
		t.Errorf("skeleton gear gave %d bows in 50 rolls", bows)
	}
	if got := tb.Roll("loot_tables/entities/cow.json", c, nil); len(got) == 0 {
		t.Error("a cow killed by a player dropped nothing")
	}
}

// TestExplorationMap checks that a camp's map leads where the opener's biome says, and
// anywhere without an opener.
func TestExplorationMap(t *testing.T) {
	c := &loot.EntityContext{Random: testRandom{rand.New(rand.NewPCG(1, 2))}}
	k := loot.Condition{Condition: "biome_has_tag", Tag: "birch", Operator: "!="}
	if !k.Applies(c) {
		t.Error("the condition stopped a roll without an opener")
	}
	c.BiomeHasTag = func(tag string) bool { return tag == "birch" }
	if k.Applies(c) {
		t.Error("!= let its own biome through")
	}
	if k.Operator = "=="; !k.Applies(c) {
		t.Error("== stopped its own biome")
	}
	tb, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	maps := 0
	for range 200 {
		for _, d := range tb.Roll("loot_tables/chests/abandoned_camp_secret_chest.json", c, nil) {
			if d.Map != "" && d.Name == itemname.FilledMap {
				maps++
			}
		}
	}
	if maps == 0 {
		t.Error("no explorer map in 200 rolls of a camp's chest")
	}
}

// TestLootingKeepsNone checks that Looting adds nothing to a drop whose own count came out as 0.
// In a recording of 624 spiders each, 29 % left no string without Looting and 33 % with Looting III.
func TestLootingKeepsNone(t *testing.T) {
	tb, err := loot.NewEntityTables()
	if err != nil {
		t.Fatal(err)
	}
	const rolls = 3000
	for _, level := range []int32{0, 3} {
		c := &loot.EntityContext{Random: testRandom{rand.New(rand.NewPCG(3, 4))}, KillerPlayer: true, Looting: level}
		with, most := 0, int32(0)
		for range rolls {
			for _, d := range tb.Roll(loot.TablePath("entities/spider"), c, nil) {
				if d.Name == itemname.String && d.Count > 0 {
					with++
					most = max(most, d.Count)
				}
			}
		}
		// 0 to 2 of them, evenly.
		if share := float32(with) / rolls; share < 0.62 || share > 0.71 || most != 2+level {
			t.Errorf("Looting %d: string from %.2f of the spiders, at most %d", level, share, most)
		}
	}
}
