package world

import (
	"fmt"
	"strings"
	"testing"

	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// secret marks what no client may get in the tests' compounds.
const secret = "SECRET"

// secretItem is a saved item holding more items and book pages.
func secretItem(name string) map[string]any {
	return map[string]any{"Name": name, "Count": uint8(1), "Damage": int16(0), nbtkey.Tag: map[string]any{
		nbtkey.Items: []any{map[string]any{"Name": secret}},
		nbtkey.Pages: []any{map[string]any{"text": secret}},
		"kept":       "kept",
	}}
}

// secretEntity is a block entity whose own view hides nothing.
type secretEntity map[string]any

// SaveData is the compound.
func (e secretEntity) SaveData(cube.Pos) map[string]any { return e }

// NetworkData is the compound too, as a careless type's.
func (e secretEntity) NetworkData(cube.Pos) map[string]any { return e }

// TestClientDataHides checks that nothing a block holds or will be filled from reaches a
// client, whichever way its block entity is sent, and that what it draws does.
func TestClientDataHides(t *testing.T) {
	base := func(id string, more map[string]any) map[string]any {
		m := map[string]any{
			nbtkey.ID: id, nbtkey.X: int32(1), nbtkey.Y: int32(2), nbtkey.Z: int32(3), nbtkey.IsMovable: uint8(1),
			nbtkey.LootTable: secret, nbtkey.LootTableSeed: int64(7), nbtkey.Findable: uint8(1),
		}
		if _, ok := more[nbtkey.Items]; !ok {
			m[nbtkey.Items] = []any{map[string]any{"Name": secret}}
		}
		for k, v := range more {
			m[k] = v
		}
		return m
	}
	for name, tc := range map[string]struct {
		saved map[string]any
		// want are the fields that must be there.
		want []string
	}{
		"chest":        {saved: base(nbtkey.BlockEntityChest, nil)},
		"unknown type": {saved: base("Something", map[string]any{"other": "kept"}), want: []string{"other"}},
		"untouched suspicious sand": {saved: base(nbtkey.BlockEntityBrushableBlock, map[string]any{
			"item": map[string]any{"Name": secret}, brushCountTag: int32(0), "brush_direction": uint8(6), "type": "minecraft:suspicious_sand",
		}), want: []string{brushCountTag, "brush_direction", "type"}},
		"brushed suspicious sand": {saved: base(nbtkey.BlockEntityBrushableBlock, map[string]any{
			"item": secretItem("minecraft:bone"), brushCountTag: int32(3), "brush_direction": uint8(1), "type": "minecraft:suspicious_sand",
		}), want: []string{brushCountTag, "brush_direction", "type", "item"}},
		"decorated pot": {saved: base(nbtkey.BlockEntityDecoratedPot, map[string]any{
			"item": map[string]any{"Name": secret}, "sherds": []any{"minecraft:brick"}, "animation": uint8(1),
		}), want: []string{"sherds", "animation"}},
		"shelf": {saved: base(nbtkey.BlockEntityShelf, map[string]any{
			nbtkey.Items: []any{secretItem("minecraft:shulker_box")},
		}), want: []string{nbtkey.Items}},
		"beehive": {saved: base(nbtkey.BlockEntityBeehive, map[string]any{occupantsTag: []any{map[string]any{"SaveData": secret}}})},
		"vault": {saved: base(nbtkey.BlockEntityVault, map[string]any{
			"config": map[string]any{"loot_table": secret}, "data": map[string]any{"server_data": secret}, "display_item": secretItem("minecraft:bow"),
			"connected_players": []any{int64(1)}, "connected_particle_range": float32(4.5),
		}), want: []string{"display_item", "connected_players", "connected_particle_range"}},
		"trial spawner": {saved: base(nbtkey.BlockEntityTrialSpawner, map[string]any{
			"normal_config": map[string]any{"loot_tables_to_eject": secret}, "selected_loot_table": secret,
			"spawn_data": map[string]any{"TypeId": "minecraft:spider", "Weight": int32(1), "equipment": map[string]any{"loot_table": secret}},
		}), want: []string{"spawn_data"}},
		"moving block": {saved: base(nbtkey.BlockEntityMovingBlock, map[string]any{
			movingEntityTag: base(nbtkey.BlockEntityVault, map[string]any{"config": map[string]any{"loot_table": secret}}),
		}), want: []string{movingEntityTag}},
	} {
		t.Run(name, func(t *testing.T) {
			before := fmt.Sprint(tc.saved)
			raw, err := nbt.MarshalEncoding(tc.saved, nbt.LittleEndian)
			if err != nil {
				t.Fatal(err)
			}
			c := &Chunk{blockEntities: map[cube.Pos]BlockEntity{{1, 2, 3}: secretEntity(tc.saved)}}
			for way, got := range map[string]map[string]any{
				"live": c.networkBlockEntities()[0].Data, "saved": SavedNetworkData(tc.saved), "stored": rawNetworkData(raw),
				"kept saved": savedBlockEntity{data: tc.saved}.NetworkData(cube.Pos{}), "kept stored": savedBlockEntity{raw: raw}.NetworkData(cube.Pos{}),
			} {
				if s := fmt.Sprint(got); strings.Contains(s, secret) || strings.Contains(s, nbtkey.LootTableSeed) {
					t.Errorf("%s: the client gets %v", way, got)
				}
				for _, k := range append(tc.want, nbtkey.ID, nbtkey.X, nbtkey.Y, nbtkey.Z) {
					if _, ok := got[k]; !ok {
						t.Errorf("%s: the client misses %s in %v", way, k, got)
					}
				}
			}
			if after := fmt.Sprint(tc.saved); after != before {
				t.Errorf("the block entity's own compound changed: %s", after)
			}
		})
	}
}

// TestLecternShowsPages checks a lectern's book is sent with its pages, which the client
// reads there.
func TestLecternShowsPages(t *testing.T) {
	saved := map[string]any{nbtkey.ID: nbtkey.BlockEntityLectern, "book": map[string]any{
		"Name": "minecraft:written_book", nbtkey.Tag: map[string]any{nbtkey.Pages: []any{map[string]any{"text": "read me"}}},
	}}
	raw, err := nbt.MarshalEncoding(saved, nbt.LittleEndian)
	if err != nil {
		t.Fatal(err)
	}
	for _, got := range []map[string]any{clientData(saved), rawNetworkData(raw)} {
		if !strings.Contains(fmt.Sprint(got), "read me") {
			t.Fatalf("the client gets %v", got)
		}
	}
}

// BenchmarkClientData measures a view that hides nothing, as nearly every live one.
func BenchmarkClientData(b *testing.B) {
	m := map[string]any{
		nbtkey.ID: nbtkey.BlockEntityChest, nbtkey.X: int32(1), nbtkey.Y: int32(2), nbtkey.Z: int32(3), nbtkey.IsMovable: uint8(1),
		nbtkey.PairLead: uint8(1), nbtkey.PairX: int32(2), nbtkey.PairZ: int32(3),
	}
	b.ReportAllocs()
	for b.Loop() {
		clientData(m)
	}
}
