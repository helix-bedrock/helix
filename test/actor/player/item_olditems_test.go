package player_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestOldItems checks that items saved by older versions load as today's items and join a
// stack of them: named by number, by name and aux value, with a block of 1.12, of before
// the split of the planks and of today, and spawn eggs.
func TestOldItems(t *testing.T) {
	t.Parallel()
	s, host := playertest.OpenHost(t, nil)
	state := func(name string, version int32, states map[string]any) map[string]any {
		return map[string]any{nbtkey.BlockName: name, nbtkey.States: states, nbtkey.Version: version}
	}
	for _, c := range []struct {
		what string
		m    map[string]any
		want string
	}{
		{"number", map[string]any{"id": int16(5), "Damage": int16(3)}, "minecraft:jungle_planks"},
		{"aux value", map[string]any{"Name": "minecraft:log", "Damage": int16(1)}, "minecraft:spruce_log"},
		{"dye", map[string]any{"Name": "minecraft:dye", "Damage": int16(4)}, "minecraft:lapis_lazuli"},
		{"renamed", map[string]any{"Name": "minecraft:muttonRaw", "Damage": int16(0)}, "minecraft:mutton"},
		{"slab", map[string]any{"Name": "minecraft:stone_slab", "Damage": int16(3)}, "minecraft:cobblestone_slab"},
		{"block of 1.12", map[string]any{"Name": "minecraft:planks", "Damage": int16(4), "Block": map[string]any{"name": "minecraft:planks", "val": int16(4)}}, "minecraft:acacia_planks"},
		{"block before the split", map[string]any{"Name": "minecraft:planks", "Damage": int16(2), "Block": state("minecraft:planks", 17959425, map[string]any{"wood_type": "birch"})}, "minecraft:birch_planks"},
		{"block without its aux value", map[string]any{"Name": "minecraft:planks", "Damage": int16(0), "Block": state("minecraft:planks", 17959425, map[string]any{"wood_type": "birch"})}, "minecraft:birch_planks"},
		{"block of today", map[string]any{"Name": blockname.Stone, "Damage": int16(0), "Block": state(blockname.Stone, 18491392, map[string]any{})}, blockname.Stone},
		{"egg by number", map[string]any{"Name": "minecraft:spawn_egg", "Damage": int16(10)}, "minecraft:chicken_spawn_egg"},
		{"egg by mob", map[string]any{"Name": "minecraft:spawn_egg", "Damage": int16(0), "ItemIdentifier": "minecraft:fox"}, "minecraft:fox_spawn_egg"},
	} {
		c.m["Count"] = uint8(1)
		now, ok := s.NewItem(c.want, 1, 0)
		if !ok {
			t.Fatalf("no item %s", c.want)
		}
		if it := host.FromNBT(c.m); !host.StacksWith(it, now) {
			t.Errorf("%s: loaded as %s %d %v, want %s %v", c.what, it.Name, it.Meta, it.Block, now.Name, now.Block)
		}
	}
}

// TestOldItemsInHolders checks that old items inside a bundle and a frame are brought up to
// date too.
func TestOldItemsInHolders(t *testing.T) {
	t.Parallel()
	_, host := playertest.OpenHost(t, nil)
	old := map[string]any{"Name": "minecraft:wool", "Count": uint8(1), "Damage": int16(14), "Slot": uint8(0)}
	bundle := host.FromNBT(map[string]any{"Name": "minecraft:bundle", "Count": uint8(1), "Damage": int16(0), "tag": map[string]any{
		nbtkey.StorageContent: []any{old},
	}})
	if len(bundle.Stored()) != 1 || bundle.Stored()[0].Name != "minecraft:red_wool" {
		t.Errorf("the bundle holds %v", bundle.Stored())
	}
	if it := host.LoadedItem(old); it.Name != "minecraft:red_wool" {
		t.Errorf("a holder loads %s", it.Name)
	}
}

// TestCurrentItemsLoadUnchanged checks that every item of today loads as it was saved.
func TestCurrentItemsLoadUnchanged(t *testing.T) {
	t.Parallel()
	s, host := playertest.OpenHost(t, nil)
	registry, err := data.ItemRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range registry {
		now, ok := s.NewItem(e.Name, 1, 0)
		if !ok {
			continue
		}
		if got := host.FromNBT(host.ToNBT(now)); !host.StacksWith(got, now) {
			t.Errorf("%s %v loads as %s %d %v", now.Name, now.Block, got.Name, got.Meta, got.Block)
		}
	}
}

// BenchmarkItemFromNBT is the cost of reading a current block item.
func BenchmarkItemFromNBT(b *testing.B) {
	_, host := playertest.OpenHost(b, nil)
	read := host.FromNBT
	m := map[string]any{"Name": blockname.Stone, "Count": uint8(1), "Damage": int16(0), "WasPickedUp": uint8(0), "Block": map[string]any{
		nbtkey.BlockName: blockname.Stone, nbtkey.States: map[string]any{}, nbtkey.Version: int32(18168865),
	}}
	b.ReportAllocs()
	for b.Loop() {
		read(m)
	}
}
