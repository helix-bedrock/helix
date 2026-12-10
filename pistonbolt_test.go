package helix

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// boltBlock is one block of the piston bolt, relative to its corner.
type boltBlock struct {
	x, y, z int
	name    string
	states  map[string]any
}

// pistonBoltBlocks is a player-built piston bolt: an observer starts a line of pistons
// that push the lanes beside a rail, and the pushes carry a minecart from the rail on the
// gold block over three curves to the rail on the emerald block.
var pistonBoltBlocks = []boltBlock{
	{0, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{0, 1, 3, "minecraft:white_stained_glass", map[string]any{}},
	{0, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{0, 2, 0, "minecraft:white_concrete", map[string]any{}},
	{0, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{0, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{0, 2, 3, "minecraft:white_stained_glass", map[string]any{}},
	{0, 2, 4, "minecraft:white_concrete", map[string]any{}},
	{0, 3, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{0, 3, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "none"}},
	{0, 3, 3, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{0, 3, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{1, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{1, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{1, 2, 0, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(3)}},
	{1, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{1, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{1, 2, 3, "minecraft:white_concrete", map[string]any{}},
	{1, 2, 4, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(3)}},
	{1, 3, 1, "minecraft:piston", map[string]any{"facing_direction": int32(4)}},
	{1, 3, 3, "minecraft:piston", map[string]any{"facing_direction": int32(4)}},
	{2, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{2, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{2, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{2, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{2, 2, 2, "minecraft:emerald_block", map[string]any{}},
	{2, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{2, 3, 2, "minecraft:rail", map[string]any{"rail_direction": int32(1)}},
	{3, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{3, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{3, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{3, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "side"}},
	{3, 2, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "none"}},
	{3, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{3, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{3, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(0), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(0)}},
	{3, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(0)}},
	{4, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{4, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{4, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{4, 2, 0, "minecraft:white_concrete", map[string]any{}},
	{4, 2, 1, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west", "repeater_delay": int32(1)}},
	{4, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{4, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{4, 3, 0, "minecraft:white_stained_glass", map[string]any{}},
	{4, 3, 1, "minecraft:end_rod", map[string]any{"facing_direction": int32(2)}},
	{4, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{5, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{5, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{5, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{5, 2, 0, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(1)}},
	{5, 2, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{5, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{5, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{5, 3, 1, "minecraft:piston", map[string]any{"facing_direction": int32(1)}},
	{5, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{6, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{6, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{6, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "up", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{6, 2, 1, "minecraft:white_concrete", map[string]any{}},
	{6, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{6, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{6, 3, 1, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(4)}},
	{6, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{7, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{7, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{7, 2, 0, "minecraft:white_stained_glass", map[string]any{}},
	{7, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{7, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{7, 3, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "side"}},
	{7, 3, 1, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(5)}},
	{7, 3, 2, "minecraft:rail", map[string]any{"rail_direction": int32(8)}},
	{7, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{8, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{8, 1, 3, "minecraft:white_stained_glass", map[string]any{}},
	{8, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{8, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "up"}},
	{8, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{8, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{8, 2, 3, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{8, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{8, 3, 3, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(0), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{9, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{9, 1, 3, "minecraft:white_stained_glass", map[string]any{}},
	{9, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{9, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{9, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{9, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{9, 2, 3, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west", "repeater_delay": int32(1)}},
	{9, 2, 4, "minecraft:white_concrete", map[string]any{}},
	{9, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(0)}},
	{9, 3, 3, "minecraft:end_rod", map[string]any{"facing_direction": int32(3)}},
	{9, 3, 4, "minecraft:white_stained_glass", map[string]any{}},
	{10, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{10, 1, 3, "minecraft:white_stained_glass", map[string]any{}},
	{10, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{10, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{10, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{10, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{10, 2, 3, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{10, 2, 4, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(1)}},
	{10, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{10, 3, 3, "minecraft:piston", map[string]any{"facing_direction": int32(1)}},
	{11, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{11, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{11, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{11, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{11, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{11, 2, 3, "minecraft:white_concrete", map[string]any{}},
	{11, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "up", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{11, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{11, 3, 3, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(4)}},
	{12, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{12, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{12, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{12, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{12, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{12, 2, 4, "minecraft:white_stained_glass", map[string]any{}},
	{12, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(1), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{12, 3, 2, "minecraft:rail", map[string]any{"rail_direction": int32(7)}},
	{12, 3, 3, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(5)}},
	{12, 3, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{13, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{13, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{13, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{13, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "side"}},
	{13, 2, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "none"}},
	{13, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{13, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "up"}},
	{13, 3, 1, "minecraft:white_stained_glass_pane", map[string]any{"minecraft:connection_east": uint8(0), "minecraft:connection_north": uint8(0), "minecraft:connection_south": uint8(0), "minecraft:connection_west": uint8(1)}},
	{14, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{14, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{14, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{14, 2, 0, "minecraft:white_concrete", map[string]any{}},
	{14, 2, 1, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "west", "repeater_delay": int32(1)}},
	{14, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{14, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{14, 3, 0, "minecraft:white_stained_glass", map[string]any{}},
	{14, 3, 1, "minecraft:end_rod", map[string]any{"facing_direction": int32(2)}},
	{15, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{15, 1, 1, "minecraft:white_stained_glass", map[string]any{}},
	{15, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{15, 2, 0, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "east", "repeater_delay": int32(1)}},
	{15, 2, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{15, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{15, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{15, 3, 1, "minecraft:piston", map[string]any{"facing_direction": int32(1)}},
	{16, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{16, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{16, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "up", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{16, 2, 1, "minecraft:white_concrete", map[string]any{}},
	{16, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{16, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{16, 3, 1, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(4)}},
	{17, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{17, 1, 4, "minecraft:white_stained_glass", map[string]any{}},
	{17, 2, 0, "minecraft:white_stained_glass", map[string]any{}},
	{17, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{17, 2, 2, "minecraft:gold_block", map[string]any{}},
	{17, 2, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "side"}},
	{17, 3, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "side", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "side"}},
	{17, 3, 1, "minecraft:sticky_piston", map[string]any{"facing_direction": int32(5)}},
	{17, 3, 2, "minecraft:rail", map[string]any{"rail_direction": int32(8)}},
	{18, 0, 1, "minecraft:white_stained_glass", map[string]any{}},
	{18, 0, 2, "minecraft:white_stained_glass", map[string]any{}},
	{18, 0, 3, "minecraft:white_stained_glass", map[string]any{}},
	{18, 0, 4, "minecraft:white_stained_glass", map[string]any{}},
	{18, 1, 0, "minecraft:white_stained_glass", map[string]any{}},
	{18, 1, 1, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "up", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{18, 1, 2, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "none"}},
	{18, 1, 3, "minecraft:unpowered_repeater", map[string]any{"minecraft:cardinal_direction": "north", "repeater_delay": int32(0)}},
	{18, 1, 4, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "side", "redstone_signal": int32(0), "redstone_south": "none", "redstone_west": "up"}},
	{18, 2, 0, "minecraft:redstone_wire", map[string]any{"redstone_east": "none", "redstone_north": "none", "redstone_signal": int32(0), "redstone_south": "side", "redstone_west": "up"}},
	{18, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{18, 2, 2, "minecraft:white_stained_glass", map[string]any{}},
	{18, 2, 3, "minecraft:white_stained_glass", map[string]any{}},
	{19, 1, 2, "minecraft:white_concrete", map[string]any{}},
	{19, 2, 1, "minecraft:white_stained_glass", map[string]any{}},
	{19, 2, 2, "minecraft:observer", map[string]any{"minecraft:facing_direction": "up", "powered_bit": uint8(0)}},
	{19, 2, 3, "minecraft:white_stained_glass", map[string]any{}},
}

// TestPistonBoltCarriesCart runs the piston bolt and checks that the cart ends where it does
// in BDS 1.26.70: on the straight rail over the emerald block, at x 2.885, z 2.5.
func TestPistonBoltCarriesCart(t *testing.T) {
	s, _ := runServer(t, testConfig(t))
	d := s.overworld
	ticket := d.KeepLoaded(world.Radius(16, 8, 20), true)
	defer ticket.Release()
	const oy = 100
	run := func(fn func(r *world.Region)) {
		done := make(chan struct{})
		d.RunAt(mcdb.ChunkPos{}, func(r *world.Region) { fn(r); close(done) })
		<-done
	}
	waitFor(t, "chunks", func() bool {
		ok := false
		run(func(r *world.Region) { _, ok = r.Block(cube.Pos{31, oy, 15}, 0) })
		return ok
	})
	blocks := s.reg.Blocks
	place := func(r *world.Region, b boltBlock) {
		id, ok := blocks.Block(b.name)
		if !ok {
			t.Fatalf("no block %s", b.name)
		}
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range b.states {
			all[k] = v
		}
		if id, ok = blocks.StateID(b.name, all); !ok {
			t.Fatalf("no state %s %v", b.name, b.states)
		}
		r.SetBlock(cube.Pos{b.x, oy + b.y, b.z}, 0, id)
	}
	var cart *world.Entity
	run(func(r *world.Region) {
		for _, b := range pistonBoltBlocks {
			place(r, b)
		}
		cart = s.Host().SpawnMinecart(d, "minecraft:minecart", mgl32.Vec3{17.5, oy + 3, 2.5}).Entity()
	})
	var tick int64
	run(func(r *world.Region) { tick = r.CurrentTick() })
	waitFor(t, "the circuits to settle", func() bool {
		var now int64
		run(func(r *world.Region) { now = r.CurrentTick() })
		return now >= tick+40
	})
	// Placing a block in front of the observer fires it, as a player placing one would.
	run(func(r *world.Region) {
		place(r, boltBlock{19, 3, 2, "minecraft:stone", nil})
		r.UpdateNeighbours(cube.Pos{19, oy + 3, 2})
		tick = r.CurrentTick()
	})
	// Each tick's cart x and z as BDS logged them (BDS 1.26.70 with a gdb trace): a push
	// and the snap onto the next rail come in the same tick, as BDS ticks actors after the
	// pistons (block actors).
	want := [][2]float32{{13.51, 2.25}, {12.3175, 2.8175}, {8.51, 2.8175}, {7.2838, 2.2162}, {3.51, 2.2162}, {2.885, 2.5}}
	var got [][2]float32
	start := cart.Position()
	waitFor(t, "the bolt to run", func() bool {
		var now int64
		run(func(r *world.Region) {
			now = r.CurrentTick()
			if p := cart.Position(); (len(got) > 0 || p != start) && len(got) < len(want) {
				got = append(got, [2]float32{p[0], p[2]})
			}
		})
		return now >= tick+60
	})
	for i, w := range want {
		if i >= len(got) || math.Abs(float64(got[i][0]-w[0])) > 1e-3 || math.Abs(float64(got[i][1]-w[1])) > 1e-3 {
			t.Fatalf("cart %d ticks after the first push at x, z %v, want %v", i, got, want)
		}
	}
	var pos mgl32.Vec3
	run(func(r *world.Region) { pos = cart.Position() })
	if math.Abs(float64(pos[0]-2.885)) > 1e-3 || math.Abs(float64(pos[2]-2.5)) > 1e-3 {
		t.Fatalf("cart at %v, want x 2.885, z 2.5 (on the rail over the emerald block)", pos)
	}
}
