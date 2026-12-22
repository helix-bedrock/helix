package main

import (
	"strings"
	"testing"
)

// TestSNBTTypes checks each tag type's suffix, quoting, sorted keys, nesting and arrays.
func TestSNBTTypes(t *testing.T) {
	v := map[string]any{
		"b": uint8(1), "s": int16(2), "i": int32(3), "l": int64(4), "f": float32(20), "d": 0.5,
		"str": `a"b`, "list": []any{int32(1), int32(2)}, "empty": map[string]any{},
		"nested": map[string]any{"x": []any{map[string]any{"y": "z"}}},
		"bytes":  [2]uint8{1, 2}, "ints": [1]int32{7}, "longs": [1]int64{8}, "odd key": int32(0),
	}
	want := `{
  b: 1b,
  bytes: [B; 1b, 2b],
  d: 0.5d,
  empty: {},
  f: 20.0f,
  i: 3,
  ints: [I; 7],
  l: 4L,
  list: [1, 2],
  longs: [L; 8L],
  nested: {
    x: [
      {
        y: "z"
      }
    ]
  },
  "odd key": 0,
  s: 2s,
  str: "a\"b"
}`
	if got := snbt(v, false); got != want {
		t.Fatalf("snbt:\n%s\nwant:\n%s", got, want)
	}
	if got := snbt(map[string]any{"k": "v"}, true); !strings.Contains(got, "§bk§f: §a\"v\"§f") {
		t.Fatalf("colours: %q", got)
	}
}

// TestNBTCut checks the cut at the line and character limits.
func TestNBTCut(t *testing.T) {
	text := "1\n2\n3\n4\n5"
	if got := nbtCut(text, 10, 1000); got != text {
		t.Fatalf("uncut: %q", got)
	}
	if got := nbtCut(text, 2, 1000); got != "1\n2\n§f... (3 more lines, use a path)" {
		t.Fatalf("lines: %q", got)
	}
	if got := nbtCut(text, 10, 4); got != "1\n2\n§f... (3 more lines, use a path)" {
		t.Fatalf("chars: %q", got)
	}
}

// TestNBTPath checks names, indexes and errors.
func TestNBTPath(t *testing.T) {
	v := map[string]any{"Items": []any{map[string]any{"Name": "minecraft:stone"}}}
	if got, err := nbtPath(v, "Items[0].Name"); err != nil || got != "minecraft:stone" {
		t.Fatalf("path: %v %v", got, err)
	}
	for _, bad := range []string{"Nope", "Items[1]", "Items[x]", "Items[0", "Items.Name"} {
		if _, err := nbtPath(v, bad); err == nil {
			t.Fatalf("%s: no error", bad)
		}
	}
}
