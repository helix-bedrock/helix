package test

import (
	"maps"
	"testing"

	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
	"github.com/helix-bedrock/world/nbtkey"
)

// TestSetWithoutSupport sets blocks in the air with a command and with a structure and compares
// what is there after the tick they are set in, after a few more, and what dropped, with BDS
// 1.26.70, measured.
func TestSetWithoutSupport(t *testing.T) {
	w := &itemWatch{testPlugin: testPlugin{info: helix.Info{Name: "watch", Description: "A test.", Version: "1.0.0"}, did: &calls{}}, items: map[int]map[string]int{}}
	s, _ := runServer(t, testConfig(t, w))
	h := s.Host()
	d, blocks := h.Overworld(), h.Registry().Blocks
	const x, y = 8, 100
	air, water := blockname.Air, blockname.Water
	// Each block is set alone; end is what is left of it, half what a structure leaves at once of half
	// a block two high, and drop the item that comes out.
	cases := []struct {
		name   string
		states map[string]any
		end    string
		drop   string
		half   bool
	}{
		{name: blockname.Torch, end: air, drop: blockname.Torch},
		{name: blockname.RedstoneTorch, end: air, drop: blockname.RedstoneTorch},
		{name: blockname.SoulTorch, end: blockname.SoulTorch},
		{name: blockname.StandingBanner, end: air, drop: itemname.Banner},
		{name: blockname.WallBanner, end: air, drop: itemname.Banner},
		{name: blockname.WallBanner, states: map[string]any{statename.FacingDirection: int32(cube.FaceEast)}, end: air, drop: itemname.Banner},
		{name: blockname.Frame, end: air, drop: blockname.Frame},
		{name: blockname.GlowFrame, end: air, drop: blockname.GlowFrame},
		{name: blockname.StoneButton, end: air, drop: blockname.StoneButton},
		{name: blockname.Rail, end: air, drop: blockname.Rail},
		{name: blockname.TripwireHook, end: air, drop: blockname.TripwireHook},
		{name: blockname.StandingSign, end: blockname.StandingSign},
		{name: blockname.Lever, end: blockname.Lever},
		{name: blockname.WhiteCarpet, end: blockname.WhiteCarpet},
		{name: blockname.Ladder, end: blockname.Ladder},
		{name: blockname.Lantern, end: blockname.Lantern},
		{name: blockname.StonePressurePlate, end: blockname.StonePressurePlate},
		{name: blockname.Dandelion, end: blockname.Dandelion},
		{name: blockname.SeaPickle, end: water, drop: blockname.SeaPickle},
		{name: blockname.Seagrass, end: water},
		{name: blockname.TubeCoralFan, end: water},
		{name: blockname.DeadTubeCoralFan, end: blockname.DeadTubeCoralFan},
		{name: blockname.SnowLayer, end: air},
		{name: blockname.WoodenDoor, end: blockname.WoodenDoor, half: true},
		{name: blockname.Bed, end: blockname.Bed, half: true},
		{name: blockname.Lilac, states: map[string]any{statename.UpperBlockBit: uint8(1)}, end: blockname.Lilac, half: true},
	}
	at := func(i int) cube.Pos { return cube.Pos{x, y, i*holderLaneWidth + holderLaneWidth/2} }
	ticket := d.KeepLoaded(world.Radius(x, int32(at(len(cases))[2])/2, int32(at(len(cases))[2])), true) //nolint:gosec // small
	defer ticket.Release()
	anchor := mcdb.ChunkPos{}
	regiontest.Wait(t, d, anchor, func(r *world.Region) bool {
		for i := range cases {
			if _, ok := r.Block(at(i), 0); !ok {
				return false
			}
		}
		return true
	})
	d.Scheduler().Freeze()
	id := func(name string, states map[string]any) uint32 {
		b, ok := blocks.Block(name)
		if !ok {
			t.Fatal("no block", name)
		}
		if states != nil {
			all := maps.Clone(blocks.States(b))
			maps.Copy(all, states)
			if b, ok = blocks.StateID(name, all); !ok {
				t.Fatal("no state of", name, states)
			}
		}
		return b
	}
	for _, how := range []string{"command", "structure"} {
		w.take()
		// A few ticks after a block looks, its drops are out too.
		const ticks = 6
		n := 0
		regiontest.Wait(t, d, anchor, func(r *world.Region) bool {
			for i, c := range cases {
				block := id(c.name, c.states)
				if n > 0 {
					break
				}
				// A door set by a command has its upper half above.
				for _, pos := range []cube.Pos{at(i), at(i).Side(cube.FaceUp)} {
					r.SetBlock(pos, 1, blocks.Air())
					r.SetBlock(pos, 0, blocks.Air())
				}
				switch how {
				case "command":
					h.PlaceCommandBlock(r, at(i), block)
					h.SettleCommandBlock(r, at(i))
					r.UpdateNeighbours(at(i))
				default:
					one := mcdb.NewStructureTemplate([3]int32{1, 1, 1}, [3]int32{})
					source, _ := blocks.Block(water)
					one.Palette = []map[string]any{{nbtkey.BlockName: c.name, nbtkey.States: blocks.States(block), nbtkey.Version: blocks.Version(block)},
						{nbtkey.BlockName: water, nbtkey.States: blocks.States(source), nbtkey.Version: blocks.Version(source)}}
					one.Layers = [2][]int32{{0}, {mcdb.StructureVoid}}
					if c.end == water {
						// One saved with the water it had.
						one.Layers[1][0] = 1
					}
					h.LoadStructureAt(r, one, at(i), player.StructureLoad{IncludeBlocks: true, Integrity: 100})
				}
				want := c.name
				if c.half && how == "structure" {
					want = air
				}
				if now, _ := r.Block(at(i), 0); blocks.Name(now) != want {
					t.Errorf("%s %s: %s in the tick it was set, want %s", how, c.name, blocks.Name(now), want)
				}
			}
			n++
			return n > ticks
		})
		drops := w.take()
		regiontest.Run(d, anchor, func(r *world.Region) {
			for i, c := range cases {
				end, want := c.end, map[string]int{}
				if c.drop != "" {
					want[c.drop] = 1
				}
				if how == "structure" && c.half {
					end, want = air, nil
				}
				now, _ := r.Block(at(i), 0)
				if blocks.Name(now) != end {
					t.Errorf("%s %s: %s is left, want %s", how, c.name, blocks.Name(now), end)
				}
				if !maps.Equal(drops[i], want) {
					t.Errorf("%s %s: %v dropped, want %v", how, c.name, drops[i], want)
				}
			}
		})
	}
}
