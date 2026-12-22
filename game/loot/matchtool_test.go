package loot

import (
	"encoding/json"
	"testing"
)

// TestMatchTool checks a tool, and an empty hand, against each thing match_tool can ask.
func TestMatchTool(t *testing.T) {
	sword := &Tool{
		Name: "minecraft:iron_sword", Count: 1, Durability: 250,
		Enchants: []Enchant{{ID: "looting", Level: 2}},
		HasTag:   func(tag string) bool { return tag == "minecraft:is_sword" },
	}
	for _, c := range []struct {
		ask  string
		want bool
	}{
		{`"item":"minecraft:iron_sword"`, true},
		{`"item":"minecraft:stick"`, false},
		{`"count":1`, true},
		{`"count":[5,1]`, true},
		{`"count":{"range_min":2}`, false},
		{`"durability":{"range_min":250,"range_max":250}`, true},
		{`"durability":251`, false},
		{`"enchantments":[{"enchantment":"looting","levels":2}]`, true},
		{`"enchantments":[{"enchantment":"looting","levels":3}]`, false},
		{`"minecraft:match_tool_filter_any":["minecraft:is_axe","minecraft:is_sword"]`, true},
		{`"minecraft:match_tool_filter_none":["minecraft:is_sword"]`, false},
	} {
		var k condition
		if err := json.Unmarshal([]byte(`{"condition":"match_tool",`+c.ask+`}`), &k); err != nil {
			t.Fatal(c.ask, err)
		}
		if got := k.applies(&EntityContext{Tool: sword}); got != c.want {
			t.Errorf("%s gives %v", c.ask, got)
		}
		if k.applies(&EntityContext{}) {
			t.Errorf("%s holds for an empty hand", c.ask)
		}
	}
}
