package registry

import "testing"

// A few selection shapes read from BDS, by state: an item frame on the floor, a pressed
// button on a wall, a torch on a wall and a lever on a ceiling; an unknown block has none.
func TestSelectionShapes(t *testing.T) {
	cases := []struct {
		name  string
		state map[string]any
		want  Box
	}{
		{"minecraft:frame", map[string]any{"facing_direction": int32(1), "item_frame_map_bit": uint8(0), "item_frame_photo_bit": uint8(0)}, Box{0.125, 0, 0.125, 0.875, 0.0625, 0.875}},
		{"minecraft:stone_button", map[string]any{"facing_direction": int32(2), "button_pressed_bit": uint8(1)}, Box{0.3125, 0.375, 0.9375, 0.6875, 0.625, 1}},
		{"minecraft:torch", map[string]any{"torch_facing_direction": "north"}, Box{0.35, 0.2, 0, 0.65, 0.8, 0.3}},
		{"minecraft:lever", map[string]any{"lever_direction": "down_north_south", "open_bit": uint8(0)}, Box{0.25, 0.4, 0.25, 0.75, 1, 0.75}},
	}
	for _, c := range cases {
		got := selectionOf(c.name, c.state)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %v: %v, want %v", c.name, c.state, got, c.want)
		}
	}
	if got := selectionOf("minecraft:stone", nil); got != nil {
		t.Errorf("stone has selection %v", got)
	}
}
