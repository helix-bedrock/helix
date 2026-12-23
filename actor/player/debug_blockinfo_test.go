package player

import (
	"strings"
	"testing"
)

// TestBlockInfoSaved checks the block entity summary: keys in order, the position and ID
// left out of the list, and nothing a container holds ever in the text, only counts.
func TestBlockInfoSaved(t *testing.T) {
	huge := strings.Repeat("x", 4096)
	items := make([]any, 0, 27)
	for i := range 27 {
		items = append(items, map[string]any{"Name": "minecraft:written_book", "Count": uint8(2), "Slot": uint8(i), "tag": map[string]any{"pages": []any{huge}}})
	}
	data := map[string]any{
		"id": "Chest", "x": int32(1), "y": int32(64), "z": int32(2),
		"Items": items, "Findable": uint8(0), "CustomName": "A §cred\nname that is much too long to show",
		"Item": map[string]any{"Name": "minecraft:diamond", "Count": uint8(3)}, "Nested": map[string]any{"a": huge, "b": huge},
		"Longs": []int64{1, 2, 3}, "Mixed": []any{"a", huge}, "Speed": float32(0.5),
	}
	v := &blockInfoView{}
	out, lines := v.appendSaved(nil, data)
	text := string(out)
	want := "\n§dBlock entity: §fChest" +
		"\n §7CustomName§f: \"A cred name that is mu...\"" +
		"\n §7Findable§f: 0" +
		"\n §7Item§f: item x3" +
		"\n §7Items§f: 27 stacks, 54 items" +
		"\n §7Longs§f: [3]" +
		"\n §7Mixed§f: [2]" +
		"\n §7Nested§f: {2 keys}" +
		"\n §7Speed§f: 0.5"
	if text != want {
		t.Errorf("summary:\n%q\nwant:\n%q", text, want)
	}
	if lines != strings.Count(text, "\n") {
		t.Errorf("%d lines reported, text has %d", lines, strings.Count(text, "\n"))
	}
	if strings.Contains(text, "written_book") || strings.Contains(text, "xxxx") || len(text) > 400 {
		t.Errorf("the summary shows what the container holds (%d bytes)", len(text))
	}
}

// TestBlockInfoSavedCut checks a block entity with many keys lists blockInfoKeyMax of them
// and counts the rest.
func TestBlockInfoSavedCut(t *testing.T) {
	data := map[string]any{"id": "Big"}
	for i := range blockInfoKeyMax + 5 {
		data["k"+string(rune('a'+i))] = int32(i)
	}
	v := &blockInfoView{}
	out, lines := v.appendSaved(nil, data)
	if !strings.HasSuffix(string(out), "\n §7+5 more") || lines != blockInfoKeyMax+2 {
		t.Errorf("%d lines, text ends %q", lines, out[max(len(out)-20, 0):])
	}
}

// TestBlockInfoStates checks states list by name with their values, whatever their type.
func TestBlockInfoStates(t *testing.T) {
	v := &blockInfoView{}
	out, lines := v.appendStates(nil, 1, map[string]any{"upside_down_bit": uint8(1), "weirdo_direction": int32(2), "minecraft:cardinal_direction": "north"})
	want := "\n §7minecraft:cardinal_direction §f= \"north\"\n §7upside_down_bit §f= 1\n §7weirdo_direction §f= 2"
	if string(out) != want || lines != 4 {
		t.Errorf("states %q (%d lines), want %q (4 lines)", out, lines, want)
	}
	if out, lines = v.appendStates(nil, 1, nil); len(out) != 0 || lines != 1 {
		t.Errorf("no states: %q, %d lines", out, lines)
	}
}

// TestBlockInfoString checks a saved string is cut on a character's start.
func TestBlockInfoString(t *testing.T) {
	s := strings.Repeat("é", 20)
	got := string(appendSavedString(nil, s))
	if want := "\"" + strings.Repeat("é", 12) + "...\""; got != want {
		t.Errorf("cut string %q, want %q", got, want)
	}
}
