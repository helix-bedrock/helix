package connect_test

import (
	"testing"
	"time"

	"github.com/helix-bedrock/helix/block/connect"
	"github.com/helix-bedrock/helix/block/liquid"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

const surfaceY = -60

// TestFences places a fence by another fence, a nether brick fence and stone,
// and takes the stone away again.
func TestFences(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	table, err := connect.New(reg.Blocks)
	if err != nil {
		t.Fatal(err)
	}
	db, err := mcdb.Config{Blocks: reg.Blocks}.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	r, _ := mcdb.Overworld.Range()
	flat, err := world.ParseFlat("", reg.Blocks, reg.Biomes, r)
	if err != nil {
		t.Fatal(err)
	}
	conf := world.DefaultConfig()
	conf.Store, conf.Blocks, conf.Biomes, conf.Generator = db, reg.Blocks, reg.Biomes, flat
	ticker := connect.NewTicker(table, liquid.New(reg.Blocks))
	conf.Ticker = ticker
	d, err := world.New(conf)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	v := d.AddViewer(func(packet.Packet) {}, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	select {
	case <-v.Ready():
	case <-time.After(testwait.Limit):
		t.Fatal("zone never loaded")
	}
	fence, _ := reg.Blocks.Block("minecraft:oak_fence")
	nether, _ := reg.Blocks.Block("minecraft:nether_brick_fence")
	stone, _ := reg.Blocks.Block("minecraft:stone")
	at := cube.Pos{8, surfaceY, 8}
	regiontest.Run(d, mcdb.ChunkPos{}, func(r *world.Region) {
		arm := func(pos cube.Pos, key string) uint8 {
			b, _ := r.Block(pos, 0)
			v, _ := reg.Blocks.States(b)["minecraft:connection_"+key].(uint8)
			return v
		}
		place := func(pos cube.Pos, block uint32) {
			r.SetBlock(pos, 0, table.Connected(r, pos, block))
			r.UpdateNeighbours(pos)
		}
		place(at, fence)
		place(at.Side(cube.FaceNorth), fence)
		place(at.Side(cube.FaceEast), nether)
		place(at.Side(cube.FaceWest), stone)
		if arm(at, "north") != 1 || arm(at.Side(cube.FaceNorth), "south") != 1 {
			t.Error("two oak fences did not join")
		}
		if arm(at, "east") != 0 {
			t.Error("an oak fence joined a nether brick fence")
		}
		if arm(at, "west") != 1 {
			t.Error("a fence did not join stone")
		}
		r.SetBlock(at.Side(cube.FaceWest), 0, reg.Blocks.Air())
		r.UpdateNeighbours(at.Side(cube.FaceWest))
		if arm(at, "west") != 0 {
			t.Error("a fence kept its arm when the stone went")
		}
		// A wire joins the hook that faces it and wire, not stone or a hook facing away.
		wire, _ := reg.Blocks.Block("minecraft:trip_wire")
		hook := func(direction int32) uint32 {
			id, ok := reg.Blocks.StateID("minecraft:tripwire_hook", map[string]any{"attached_bit": uint8(0), "direction": direction, "powered_bit": uint8(0)})
			if !ok {
				t.Error("no hook state")
			}
			return id
		}
		mid := cube.Pos{12, surfaceY, 8}
		place(mid.Side(cube.FaceWest), hook(3))
		place(mid.Side(cube.FaceEast), hook(3))
		place(mid.Side(cube.FaceNorth), stone)
		place(mid, wire)
		if arm(mid, "west") != 1 || arm(mid, "east") != 0 || arm(mid, "north") != 0 {
			t.Errorf("wire arms: west %d east %d north %d", arm(mid, "west"), arm(mid, "east"), arm(mid, "north"))
		}
		place(mid.Side(cube.FaceEast), hook(1))
		if arm(mid, "east") != 1 {
			t.Error("a wire did not join a hook placed after it")
		}
		place(mid.Side(cube.FaceSouth), wire)
		if arm(mid, "south") != 1 || arm(mid.Side(cube.FaceSouth), "north") != 1 {
			t.Error("two wires did not join")
		}
		// Stairs: one facing north with a west-facing stair in front is an outer
		// corner; one with a west-facing stair behind is an inner corner.
		stair := func(weirdo int32) uint32 {
			id, ok := reg.Blocks.StateID("minecraft:oak_stairs", map[string]any{"minecraft:corner": "none", "upside_down_bit": uint8(0), "weirdo_direction": weirdo})
			if !ok {
				t.Error("no stair state")
			}
			return id
		}
		corner := func(pos cube.Pos) string {
			b, _ := r.Block(pos, 0)
			v, _ := reg.Blocks.States(b)["minecraft:corner"].(string)
			return v
		}
		s := cube.Pos{4, surfaceY, 4}
		place(s.Side(cube.FaceNorth), stair(1))
		place(s, stair(3))
		if corner(s) != "outer_left" || corner(s.Side(cube.FaceNorth)) != "none" {
			t.Errorf("outer stairs: %s, front %s", corner(s), corner(s.Side(cube.FaceNorth)))
		}
		in := cube.Pos{4, surfaceY, 12}
		place(in, stair(3))
		place(in.Side(cube.FaceSouth), stair(1))
		if corner(in) != "inner_left" {
			t.Errorf("inner stair: %s", corner(in))
		}
		// Walls: three in a row join with short arms, the middle one without a post; a
		// block on top makes the arms tall one tick later; fences do not join, panes do.
		wall, _ := reg.Blocks.Block("minecraft:cobblestone_wall")
		pane, _ := reg.Blocks.Block("minecraft:glass_pane")
		wallState := func(pos cube.Pos) (n, e, s, w string, post uint8) {
			b, _ := r.Block(pos, 0)
			st := reg.Blocks.States(b)
			n, _ = st["wall_connection_type_north"].(string)
			e, _ = st["wall_connection_type_east"].(string)
			s, _ = st["wall_connection_type_south"].(string)
			w, _ = st["wall_connection_type_west"].(string)
			post, _ = st["wall_post_bit"].(uint8)
			return n, e, s, w, post
		}
		tick := func(pos cube.Pos) {
			b, _ := r.Block(pos, 0)
			if !r.HasScheduledTick(pos, b) {
				return
			}
			ticker.QueuedTick(r, pos, b)
		}
		row := cube.Pos{12, surfaceY, 12}
		place(row.Side(cube.FaceWest), wall)
		place(row, wall)
		place(row.Side(cube.FaceEast), wall)
		for _, p := range []cube.Pos{row.Side(cube.FaceWest), row, row.Side(cube.FaceEast)} {
			tick(p)
		}
		if n, e, s, w, post := wallState(row); n != "none" || e != "short" || s != "none" || w != "short" || post != 0 {
			t.Errorf("middle wall: n %s e %s s %s w %s post %d", n, e, s, w, post)
		}
		if _, e, _, w, post := wallState(row.Side(cube.FaceWest)); e != "short" || w != "none" || post != 1 {
			t.Errorf("end wall: e %s w %s post %d", e, w, post)
		}
		place(row.Side(cube.FaceUp), stone)
		tick(row)
		if _, e, _, w, post := wallState(row); e != "tall" || w != "tall" || post != 0 {
			t.Errorf("wall under stone: e %s w %s post %d", e, w, post)
		}
		place(row.Side(cube.FaceNorth), fence)
		place(row.Side(cube.FaceSouth), pane)
		tick(row)
		if n, _, s, _, post := wallState(row); n != "none" || s != "tall" || post != 1 {
			t.Errorf("wall by fence and pane: n %s s %s post %d", n, s, post)
		}
	})
}
