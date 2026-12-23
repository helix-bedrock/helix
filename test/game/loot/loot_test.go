package loot_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/game/loot"

	"github.com/helix-bedrock/helix-data/itemname"
)

func TestDrops(t *testing.T) {
	table, err := loot.New()
	if err != nil {
		t.Fatal(err)
	}
	one := func(block string, c loot.Context) loot.Stack {
		t.Helper()
		r := table.Roll(block, &c)
		if len(r.Stacks) != 1 {
			t.Fatalf("%s dropped %+v", block, r)
		}
		return r.Stacks[0]
	}
	if s := one(blockname.Stone, loot.Context{}); s.Name != blockname.Cobblestone {
		t.Errorf("stone dropped %+v", s)
	}
	if s := one(blockname.Stone, loot.Context{Silk: true}); !s.Self || s.Name != blockname.Stone {
		t.Errorf("stone with Silk Touch dropped %+v", s)
	}
	if s := one(blockname.Chest, loot.Context{CustomName: "loot"}); !s.Self || s.CustomName != "loot" {
		t.Errorf("chest dropped %+v", s)
	}
	if s := one(blockname.BlackConcreteDoubleSlab, loot.Context{}); s.Count != 2 {
		t.Errorf("slab table dropped %+v", s)
	}
	r := table.Roll(blockname.DiamondOre, &loot.Context{})
	if len(r.Stacks) != 1 || r.Stacks[0].Name != itemname.Diamond || r.XP < 3 || r.XP > 7 {
		t.Errorf("diamond ore gave %+v", r)
	}
	height := func(string) (int32, bool) { return 7, true }
	if s := one(blockname.SnowLayer, loot.Context{Silk: true, State: height}); s.Name != blockname.Snow {
		t.Errorf("full snow dropped %+v", s)
	}
	if r := table.Roll(blockname.SnowLayer, &loot.Context{State: height}); len(r.Stacks) != 4 || r.Stacks[0].Name != "minecraft:snowball" {
		t.Errorf("snow dropped %+v", r)
	}
	if r := table.Roll(blockname.Stone, &loot.Context{Explosion: true, Radius: 1e9}); len(r.Stacks) != 0 {
		t.Errorf("explosion left %+v", r)
	}
}
