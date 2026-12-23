package player

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestPickData picks a chest and a sign with their data and places them again: the chest's
// items and the sign's text come back, the place and kind do not travel, and the lore says so.
func TestPickData(t *testing.T) {
	t.Parallel()
	p := testPlayer(t)
	reg := p.s.reg
	table, err := newChestTable(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	p.s.chests = table
	setup, err := NewSetup(p.s.log)
	if err != nil {
		t.Fatal(err)
	}
	if p.s.game, err = setup.freezeGameplay(); err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks, Upgrader: regtest.Upgrader(t)}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	rng, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, rng)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	teachTrials(t, p.s)
	d.SetBlockEntities(chestEntities{s: p.s})
	ticket := d.KeepLoaded(world.Chunks(mcdb.ChunkPos{}), true)
	defer ticket.Release()

	chest, _ := reg.Blocks.StateID("minecraft:chest", map[string]any{cardinalState: "south"})
	sign, ok := reg.Blocks.StateID("minecraft:standing_sign", map[string]any{"ground_sign_direction": int32(0)})
	if !ok {
		t.Fatal("no sign")
	}
	from, to := cube.Pos{2, 0, 2}, cube.Pos{9, 0, 9}
	signFrom, signTo := cube.Pos{2, 0, 6}, cube.Pos{12, 0, 6}
	runIn(t, d, func(r *world.Region) {
		r.SetBlock(from, 0, chest)
		p.s.chestAt(r, from).items[3] = ItemStack{Name: "minecraft:diamond", Count: 5}
		picked := withBlockData(r, from, ItemStack{Name: "minecraft:chest", Count: 1})
		display, _ := picked.Tag["display"].(map[string]any)
		if lore, _ := display["Lore"].([]any); len(lore) != 1 || lore[0] != pickDataLore {
			t.Errorf("lore %v", display)
		}
		for _, k := range []string{"id", "x", "y", "z", "isMovable", "pairx", "pairz"} {
			if _, ok := picked.Tag[k]; ok {
				t.Errorf("picked tag keeps %s", k)
			}
		}
		r.SetBlock(to, 0, chest)
		p.s.placeBlockData(r, &Placement{Pos: to, Item: picked})
		if got := p.s.chestAt(r, to).items[3]; got.Name != "minecraft:diamond" || got.Count != 5 {
			t.Errorf("placed chest slot 3 = %v", got)
		}

		r.SetBlock(signFrom, 0, sign)
		be, _ := r.BlockEntity(signFrom)
		saved := be.SaveData(signFrom)
		front, _ := saved["FrontText"].(map[string]any)
		if front == nil {
			t.Fatalf("sign save %v", saved)
		}
		front = map[string]any{"Text": "hello"}
		saved = map[string]any{"id": saved["id"], "FrontText": front}
		loaded, _ := chestEntities{s: p.s}.Load(signFrom, saved)
		r.SetBlockEntity(signFrom, loaded)
		picked = withBlockData(r, signFrom, ItemStack{Name: "minecraft:oak_sign", Count: 1})
		r.SetBlock(signTo, 0, sign)
		p.s.placeBlockData(r, &Placement{Pos: signTo, Item: picked})
		be, _ = r.BlockEntity(signTo)
		got, _ := be.SaveData(signTo)["FrontText"].(map[string]any)
		if got["Text"] != "hello" {
			t.Errorf("placed sign text %v", got)
		}
		if x, _ := be.SaveData(signTo)["x"].(int32); x != 12 {
			t.Errorf("placed sign x %v", be.SaveData(signTo)["x"])
		}
	})
}
