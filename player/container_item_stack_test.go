package player

import (
	"testing"

	"github.com/helix-bedrock/world/nbtkey"
)

// TestStacksAcrossVersions checks that two items of one block stack when they were saved by
// different versions, and not when the block or its state differs.
func TestStacksAcrossVersions(t *testing.T) {
	stone := func(name string, version int32, states map[string]any) ItemStack {
		return ItemStack{Name: "minecraft:stone", Count: 1, Block: map[string]any{nbtkey.BlockName: name, nbtkey.States: states, nbtkey.Version: version}}
	}
	now := stone("minecraft:stone", 18168865, map[string]any{})
	if !now.stacksWith(stone("minecraft:stone", 18491392, map[string]any{})) {
		t.Error("stone from another version does not stack")
	}
	if now.stacksWith(stone("minecraft:dirt", 18168865, map[string]any{})) || now.stacksWith(stone("minecraft:stone", 18168865, map[string]any{"a": int32(1)})) {
		t.Error("different blocks stack")
	}
	if now.stacksWith(ItemStack{Name: "minecraft:stone", Count: 1}) {
		t.Error("a block stacks with an item that has none")
	}
}
