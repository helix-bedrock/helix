package registry_test

import (
	"testing"

	"github.com/helix-bedrock/helix/server/registry"
)

// A few selection shapes read from BDS, by state: an item frame on the floor, a pressed
// button on a wall, a torch on a wall and a lever on a ceiling; an unknown block has none.
func TestSelectionShapes(t *testing.T) {
	cases := []struct {
		name  string
		state map[string]any
		want  registry.Box
	}{
		{"minecraft:frame", map[string]any{"facing_direction": int32(1), "item_frame_map_bit": uint8(0), "item_frame_photo_bit": uint8(0)}, registry.Box{0.125, 0, 0.125, 0.875, 0.0625, 0.875}},
		{"minecraft:stone_button", map[string]any{"facing_direction": int32(2), "button_pressed_bit": uint8(1)}, registry.Box{0.3125, 0.375, 0.9375, 0.6875, 0.625, 1}},
		{"minecraft:torch", map[string]any{"torch_facing_direction": "north"}, registry.Box{0.35, 0.2, 0, 0.65, 0.8, 0.3}},
		{"minecraft:lever", map[string]any{"lever_direction": "down_north_south", "open_bit": uint8(0)}, registry.Box{0.25, 0.4, 0.25, 0.75, 1, 0.75}},
	}
	for _, c := range cases {
		got := registry.SelectionOf(c.name, c.state)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.state, got, c.want)
		}
	}
	if got := registry.SelectionOf("minecraft:stone", nil); got != nil {
		t.Errorf("stone has selection %v", got)
	}
}

// The plant, crop, water and technical outlines of research note section 9, by state.
func TestPlantSelectionShapes(t *testing.T) {
	bush := registry.Box{0.3, 0, 0.3, 0.7, 0.6, 0.7}
	cases := []struct {
		name  string
		state map[string]any
		want  registry.Box
	}{
		{"minecraft:wheat", map[string]any{"growth": int32(0)}, registry.Box{0, 0, 0, 1, 0.14285715, 1}},
		{"minecraft:wheat", map[string]any{"growth": int32(7)}, registry.Box{0, 0, 0, 1, 8 * 0.14285715, 1}},
		{"minecraft:torchflower_crop", map[string]any{"growth": int32(1)}, bush},
		{"minecraft:pitcher_crop", map[string]any{"growth": int32(0), "upper_block_bit": uint8(0)}, registry.Box{0.3125, -0.0625, 0.3125, 0.6875, 0.1875, 0.6875}},
		{"minecraft:pitcher_crop", map[string]any{"growth": int32(1), "upper_block_bit": uint8(0)}, registry.Box{0.1875, -0.0625, 0.1875, 0.8125, 0.875, 0.8125}},
		{"minecraft:pitcher_crop", map[string]any{"growth": int32(4), "upper_block_bit": uint8(0)}, registry.Box{0.1875, -0.0625, 0.1875, 0.8125, 1, 0.8125}},
		{"minecraft:pitcher_crop", map[string]any{"growth": int32(3), "upper_block_bit": uint8(1)}, registry.Box{0.1875, 0, 0.1875, 0.8125, 0.6875, 0.8125}},
		{"minecraft:pitcher_crop", map[string]any{"growth": int32(4), "upper_block_bit": uint8(1)}, registry.Box{0.1875, 0, 0.1875, 0.8125, 0.9375, 0.8125}},
		{"minecraft:tall_grass", map[string]any{"upper_block_bit": uint8(0)}, registry.Box{0.3, 0, 0.3, 0.7, 1, 0.7}},
		{"minecraft:sunflower", map[string]any{"upper_block_bit": uint8(1)}, bush},
		{"minecraft:short_grass", nil, registry.Box{0.1, 0, 0.1, 0.9, 0.8, 0.9}},
		{"minecraft:seagrass", map[string]any{"sea_grass_type": "default"}, registry.Box{0.1, 0, 0.1, 0.9, 0.8, 0.9}},
		{"minecraft:wither_rose", nil, bush},
		{"minecraft:oak_sapling", map[string]any{"age_bit": uint8(0)}, bush},
		{"minecraft:red_mushroom", nil, registry.Box{0.3, 0, 0.3, 0.7, 0.4, 0.7}},
		{"minecraft:nether_sprouts", nil, registry.Box{0.15, 0, 0.15, 0.85, 0.3, 0.85}},
		{"minecraft:hanging_roots", nil, registry.Box{0.15, 0.7, 0.15, 0.85, 1, 0.85}},
		{"minecraft:pink_petals", map[string]any{"growth": int32(3)}, registry.Box{0, 0, 0, 1, 0.1875, 1}},
		{"minecraft:redstone_wire", map[string]any{"redstone_signal": int32(15)}, registry.Box{0, 0, 0, 1, 0.0625, 1}},
		{"minecraft:web", nil, registry.Box{0, 0, 0, 1, 1, 1}},
		{"minecraft:portal", map[string]any{"portal_axis": "x"}, registry.Box{0, 0, 0, 1, 1, 1}},
		{"minecraft:fire", map[string]any{"age": int32(3)}, registry.Box{0, 0, 0, 1, 1, 1}},
		{"minecraft:sea_pickle", map[string]any{"cluster_count": int32(3), "dead_bit": uint8(1)}, registry.Box{0, 0, 0, 1, 0.5, 1}},
		{"minecraft:nether_wart", map[string]any{"age": int32(1)}, registry.Box{0, 0, 0, 1, 0.5, 1}},
		{"minecraft:cactus", map[string]any{"age": int32(0)}, registry.Box{0.0625, 0, 0.0625, 0.9375, 1, 0.9375}},
		{"minecraft:dead_tube_coral", nil, registry.Box{0.1, 0, 0.1, 0.9, 0.8, 0.9}},
		{"minecraft:brain_coral_fan", map[string]any{"coral_fan_direction": int32(1)}, registry.Box{0.2, 0, 0.2, 0.8, 0.4, 0.8}},
		{"minecraft:horn_coral_wall_fan", map[string]any{"coral_direction": int32(0)}, registry.Box{0.4, 0.3, 0.2, 1, 0.7, 0.8}},
		{"minecraft:horn_coral_wall_fan", map[string]any{"coral_direction": int32(3)}, registry.Box{0.2, 0.3, 0, 0.8, 0.7, 0.6}},
		{"minecraft:vine", map[string]any{"vine_direction_bits": int32(2)}, registry.Box{0, 0, 0, 0.0625, 1, 1}},
		{"minecraft:vine", map[string]any{"vine_direction_bits": int32(5)}, registry.Box{0, 0, 0, 1, 1, 1}},
		{"minecraft:glow_lichen", map[string]any{"multi_face_direction_bits": int32(2)}, registry.Box{0, 0.9375, 0, 1, 1, 1}},
		{"minecraft:sculk_vein", map[string]any{"multi_face_direction_bits": int32(0)}, registry.Box{0, 0, 0, 1, 1, 1}},
		{"minecraft:glow_lichen", map[string]any{"multi_face_direction_bits": int32(1 | 16)}, registry.Box{0, 0, 0, 1, 1, 1}},
	}
	for _, c := range cases {
		got := registry.SelectionOf(c.name, c.state)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.state, got, c.want)
		}
	}
	if r := registry.SelectionRuleOf("minecraft:soul_fire", nil); r != registry.SelectionUnmoved {
		t.Errorf("soul fire rule %d", r)
	}
	if r := registry.SelectionRuleOf("minecraft:vine", map[string]any{"vine_direction_bits": int32(0)}); r != registry.SelectionVine {
		t.Errorf("bare vine rule %d", r)
	}
	if got := registry.VineSelection(true, false); got != (registry.Box{0, 0.9375, 0, 1, 1, 1}) {
		t.Errorf("vine under a block: %v", got)
	}
	if got := registry.VineSelection(false, true); got != (registry.Box{0, 0, 0, 1, 0.0625, 1}) {
		t.Errorf("vine on a block: %v", got)
	}
}
