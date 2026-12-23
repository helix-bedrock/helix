package attach_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/block/attach"
	"github.com/helix-bedrock/helix/server/registry"
)

// Every family the block data flags has the blocks its name says, and not their look-alikes.
func TestFamilies(t *testing.T) {
	s := registry.NewSetup(nil, "minecraft")
	if err := registry.Vanilla(s); err != nil {
		t.Fatal(err)
	}
	reg, err := s.Freeze()
	if err != nil {
		t.Fatal(err)
	}
	blocks := reg.Blocks
	of := func(f attach.Family) func(uint32) bool {
		return func(b uint32) bool { return f.Of(blocks, b) }
	}
	for _, c := range []struct {
		family string
		is     func(uint32) bool
		in     []string
		out    string
	}{
		{"stairs", of(attach.Stairs), []string{blockname.OakStairs}, blockname.OakSlab},
		{"slab", of(attach.Slab), []string{blockname.OakSlab}, blockname.OakDoubleSlab},
		{"fence gate", of(attach.FenceGate), []string{blockname.FenceGate}, blockname.OakFence},
		{"fence or wall", of(attach.FenceOrWall), []string{blockname.OakFence, blockname.CobblestoneWall}, blockname.FenceGate},
		{"carpet", of(attach.Carpet), []string{blockname.RedCarpet, blockname.MossCarpet}, blockname.RedWool},
		{"button", of(attach.Button), []string{blockname.StoneButton}, blockname.Lever},
		{"door", of(attach.Door), []string{blockname.WoodenDoor, blockname.IronDoor}, blockname.IronTrapdoor},
		{"trapdoor", of(attach.Trapdoor), []string{blockname.Trapdoor, blockname.IronTrapdoor}, blockname.IronDoor},
		{"sign or banner", of(attach.SignOrBanner), []string{blockname.StandingSign, blockname.OakHangingSign, blockname.WallBanner}, blockname.Frame},
		{"plate", of(attach.PressurePlate), []string{blockname.StonePressurePlate, blockname.HeavyWeightedPressurePlate}, blockname.StoneButton},
		{"operator", of(attach.Operator), []string{blockname.CommandBlock, blockname.StructureBlock}, blockname.Dispenser},
		{"world builder", of(attach.WorldBuilder), []string{blockname.Allow, blockname.BorderBlock}, blockname.Barrier},
		{"rail", func(b uint32) bool { return attach.IsRail(blocks, b) }, []string{blockname.Rail, blockname.GoldenRail, blockname.DetectorRail, blockname.ActivatorRail}, blockname.RedstoneWire},
		{"water", func(b uint32) bool { return attach.IsWater(blocks, b) }, []string{blockname.Water, blockname.FlowingWater}, blockname.BubbleColumn},
		{"lava", func(b uint32) bool { return attach.IsLava(blocks, b) }, []string{blockname.Lava, blockname.FlowingLava}, blockname.Water},
		{"fire", func(b uint32) bool { return attach.IsFire(blocks, b) }, []string{blockname.Fire, blockname.SoulFire}, blockname.Campfire},
	} {
		for _, name := range append(c.in, c.out) {
			b, ok := blocks.Block(name)
			if !ok {
				t.Errorf("no block %s", name)
				continue
			}
			if got, want := c.is(b), name != c.out; got != want {
				t.Errorf("%s is a %s: %v, want %v", name, c.family, got, want)
			}
		}
	}
}
