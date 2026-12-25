package golem_test

import (
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/actor/mob/golem"
)

// TestCrackLevel checks the cracks change at each quarter of an iron golem's health.
func TestCrackLevel(t *testing.T) {
	for health, want := range map[int32]int32{-1: 0, 0: 0, 24: 0, 25: 1, 49: 1, 50: 2, 74: 2, 75: 3, 100: 3} {
		if got := golem.CrackLevel(health); got != want {
			t.Errorf("CrackLevel(%d) = %d, want %d", health, got, want)
		}
	}
}

// TestIronParts checks the pattern stands along either axis and needs air beside its head and feet.
func TestIronParts(t *testing.T) {
	head := cube.Pos{0, 2, 0}
	for _, arm := range []cube.Pos{{1, 1, 0}, {0, 1, 1}} {
		blocks := map[cube.Pos]string{
			{0, 1, 0}: blockname.IronBlock, {0, 0, 0}: blockname.IronBlock,
			arm: blockname.IronBlock, {-arm[0], 1, -arm[2]}: blockname.IronBlock,
		}
		at := func(p cube.Pos) string {
			if n, ok := blocks[p]; ok {
				return n
			}
			return blockname.Air
		}
		parts, ok := golem.IronParts(at, head)
		if !ok || parts[0] != head {
			t.Fatalf("arm %v: %v, %t", arm, parts, ok)
		}
		blocks[cube.Pos{arm[0], 0, arm[2]}] = blockname.Stone
		if _, ok := golem.IronParts(at, head); ok {
			t.Errorf("arm %v: built with a block beside its feet", arm)
		}
	}
}

// TestCopper checks a waxed, weathered block gives a chest of its stage and wax.
func TestCopper(t *testing.T) {
	c, ok := golem.CopperOf(blockname.WaxedWeatheredCopper)
	if !ok || c.Chest() != blockname.WaxedWeatheredCopperChest {
		t.Errorf("chest %q, %t", c.Chest(), ok)
	}
	if _, ok := golem.CopperOf(blockname.IronBlock); ok {
		t.Error("iron is copper")
	}
}

// TestStatueSave checks a statue keeps its pose, its golem and what else its save held.
func TestStatueSave(t *testing.T) {
	s := golem.LoadStatue(map[string]any{"Other": int32(5)})
	s.Pose, s.Actor = golem.Poses-1, map[string]any{"Health": int32(3)}
	got := golem.LoadStatue(s.Save(cube.Pos{1, 2, 3}))
	if got.Pose != s.Pose || got.Actor["Health"] != int32(3) || got.Save(cube.Pos{})["Other"] != int32(5) {
		t.Errorf("loaded %+v", got)
	}
	if got.NextPose() != 0 {
		t.Errorf("pose after the last is %d", got.NextPose())
	}
}
