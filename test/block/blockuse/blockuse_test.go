package blockuse_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// surfaceY is the air just above the default flat world.
const surfaceY = -60

// open starts a flat world with the zone around chunk 0,0 loaded and returns a
// way to run code on its region.
func open(t *testing.T) (*registry.Registry, func(func(*world.Region))) {
	t.Helper()
	return openBreaking(t, nil)
}

// openBreaking is open with brk breaking door halves that lost their hold.
func openBreaking(t *testing.T, brk blockuse.BreakFunc) (*registry.Registry, func(func(*world.Region))) {
	t.Helper()
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	uses := blockuse.NewTicker(reg.Blocks, liquid.New(reg.Blocks))
	uses.SetBreak(brk)
	conf.Ticker = uses
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	t.Cleanup(v.Close)
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	return reg, func(fn func(*world.Region)) {
		regiontest.Run(d, mcdb.ChunkPos{}, fn)
	}
}

// bit reads a bit state of the block at pos.
func bit(reg *registry.Registry, r *world.Region, pos cube.Pos, key string) uint8 {
	b, _ := r.Block(pos, 0)
	v, _ := reg.Blocks.States(b)[key].(uint8)
	return v
}

// TestDoor places a door, opens it from its upper half, and breaks its lower
// half to see the upper one go too.
func TestDoor(t *testing.T) {
	reg, run := open(t)
	door, _ := reg.Blocks.Block("minecraft:wooden_door")
	lower := cube.Pos{8, surfaceY, 8}
	upper := lower.Side(cube.FaceUp)
	run(func(r *world.Region) {
		if !blockuse.PlaceDoor(reg.Blocks, r, lower, door) {
			t.Fatal("door not placed")
		}
		if bit(reg, r, upper, "upper_block_bit") != 1 {
			t.Fatal("no upper half")
		}
		b, _ := r.Block(upper, 0)
		if !blockuse.Use(reg.Blocks, r, upper, b, 0) || bit(reg, r, lower, "open_bit") != 1 {
			t.Error("using the upper half did not open the door")
		}
		if bit(reg, r, upper, "open_bit") != 1 {
			t.Error("the upper half did not follow the lower one")
		}
		r.SetBlock(lower, 0, reg.Blocks.Air())
		r.UpdateNeighbours(lower)
	})
	waitFor(t, run, func(r *world.Region) bool {
		b, _ := r.Block(upper, 0)
		return b == reg.Blocks.Air()
	}, "upper half stayed without its lower half")
}

// waitFor runs done on the region until it holds, failing with msg after a minute.
func waitFor(t *testing.T, run func(func(*world.Region)), done func(r *world.Region) bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(testwait.Limit)
	for time.Now().Before(deadline) {
		var ok bool
		run(func(r *world.Region) { ok = done(r) })
		if ok {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error(msg)
}

// TestDoorBreaksWithDrops breaks a door's upper half and checks its lower half goes through
// the break func, which throws out the door item, as BDS breaks it with its drops.
func TestDoorBreaksWithDrops(t *testing.T) {
	broke := make(chan cube.Pos, 4)
	var reg *registry.Registry
	reg, run := openBreaking(t, func(r *world.Region, pos cube.Pos, _ uint32) {
		r.SetBlock(pos, 0, reg.Blocks.Air())
		r.UpdateNeighbours(pos)
		broke <- pos
	})
	door, _ := reg.Blocks.Block("minecraft:wooden_door")
	lower := cube.Pos{8, surfaceY, 8}
	upper := lower.Side(cube.FaceUp)
	run(func(r *world.Region) {
		if !blockuse.PlaceDoor(reg.Blocks, r, lower, door) {
			t.Fatal("door not placed")
		}
		r.SetBlock(upper, 0, reg.Blocks.Air())
		r.UpdateNeighbours(upper)
	})
	select {
	case at := <-broke:
		if at != lower {
			t.Errorf("broke %v, want the lower half at %v", at, lower)
		}
	case <-time.After(testwait.Limit):
		t.Fatal("the lower half was never broken with its drops")
	}
}

// TestIronDoorRefuses checks an iron door leaves the click to the held item.
func TestIronDoorRefuses(t *testing.T) {
	reg, run := open(t)
	door, _ := reg.Blocks.Block("minecraft:iron_door")
	run(func(r *world.Region) {
		if blockuse.Use(reg.Blocks, r, cube.Pos{8, surfaceY, 8}, door, 0) {
			t.Error("an iron door took the click")
		}
	})
}

// TestButtonPopsOut presses a stone button and waits for it to come back.
func TestButtonPopsOut(t *testing.T) {
	reg, run := open(t)
	button, _ := reg.Blocks.Block("minecraft:stone_button")
	at := cube.Pos{8, surfaceY, 8}
	run(func(r *world.Region) {
		r.SetBlock(at, 0, button)
		if !blockuse.Use(reg.Blocks, r, at, button, 0) || bit(reg, r, at, "button_pressed_bit") != 1 {
			t.Error("button not pressed")
		}
	})
	deadline := time.Now().Add(testwait.Limit)
	for time.Now().Before(deadline) {
		var pressed uint8
		run(func(r *world.Region) { pressed = bit(reg, r, at, "button_pressed_bit") })
		if pressed == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("button never popped out")
}

// TestDoorHold checks a door stands only where BDS gives a full-face hold on top:
// on stone, a composter's rim and a grass path, not on a fence, wall or pane.
func TestDoorHold(t *testing.T) {
	reg, run := open(t)
	table, err := attach.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	pos := cube.Pos{8, surfaceY + 1, 8}
	for name, want := range map[string]bool{
		"minecraft:stone": true, "minecraft:composter": true, "minecraft:grass_path": true,
		"minecraft:hopper": true, "minecraft:oak_fence": false, "minecraft:cobblestone_wall": false,
		"minecraft:glass_pane": false, "minecraft:iron_chain": false, "minecraft:oak_leaves": false,
	} {
		below, ok := reg.Blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		run(func(r *world.Region) {
			r.SetBlock(pos.Side(cube.FaceDown), 0, below)
			got := blockuse.DoorFits(reg.Blocks, r, pos, table.HoldsDoor, func(uint32) bool { return true })
			if got != want {
				t.Errorf("door on %s: fits %v, want %v", name, got, want)
			}
		})
	}
}

// TestRedstoneOreLightsAndGoesOut checks that touching either redstone ore lights it, that another
// block stays as it is, and that a random tick puts the lit one out while one at rest takes none.
func TestRedstoneOreLightsAndGoesOut(t *testing.T) {
	reg, run := open(t)
	ores, ticker := blockuse.OresOf(reg.Blocks), blockuse.NewTicker(reg.Blocks, liquid.New(reg.Blocks))
	pos := cube.Pos{4, surfaceY, 4}
	for _, c := range []struct{ name, lit string }{
		{blockname.RedstoneOre, blockname.LitRedstoneOre},
		{blockname.DeepslateRedstoneOre, blockname.LitDeepslateRedstoneOre},
		{blockname.Stone, blockname.Stone},
	} {
		dark, _ := reg.Blocks.Block(c.name)
		lit, _ := reg.Blocks.Block(c.lit)
		var touched, after uint32
		run(func(r *world.Region) {
			r.SetBlock(pos, 0, dark)
			ores.Light(r, pos)
			touched, _ = r.Block(pos, 0)
			if ticker.RandomTicks(touched, 0) {
				ticker.RandomTick(r, pos, touched, 0)
			}
			after, _ = r.Block(pos, 0)
		})
		if touched != lit {
			t.Errorf("%s touched is %s, want %s", c.name, reg.Blocks.Name(touched), c.lit)
		}
		if after != dark {
			t.Errorf("%s after a random tick is %s", c.name, reg.Blocks.Name(after))
		}
		if ticker.RandomTicks(dark, 0) {
			t.Errorf("%s at rest takes random ticks", c.name)
		}
	}
}
