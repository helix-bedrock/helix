package player

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/testwait"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// farChunk is a chunk no region of the test player reaches.
var farChunk = mcdb.ChunkPos{200, 200}

// farCows holds farChunk in a region of its own with cows at the given blocks of its corner.
func farCows(t *testing.T, p *Player, d *world.Dimension, at ...float32) {
	t.Helper()
	p.s.setUpMobs()
	d.SetEntityLook(p.s.lookAtEntity)
	if p.s.overworld == nil {
		p.s.overworld = d
	}
	p.s.global = newGlobal(func(v any, _ []byte) { t.Errorf("global owner panicked: %v", v) })
	t.Cleanup(p.s.global.close)
	ticket := d.KeepLoaded(world.Chunks(farChunk), false)
	t.Cleanup(ticket.Release)
	for _, x := range at {
		if _, ok := p.s.SpawnMob(d, entityname.Cow, mgl32.Vec3{3200 + x, -50, 3208.5}, 0); !ok {
			t.Fatal("no cow")
		}
	}
}

// cowsOf are the cows a selector of a command block at the test player's region finds.
func cowsOf(p *Player, r *world.Region, args ...command.SelectorArg) []EntityTarget {
	src := &CommandBlockSource{h: p.s, r: r, d: r.Dimension(), pos: cube.Pos{1, -50, 8}}
	var out []EntityTarget
	args = append(args, command.SelectorArg{Key: "type", Value: "cow"})
	for _, target := range src.Targets(command.Selector{Kind: "e", Args: args}) {
		if e, ok := target.(EntityTarget); ok {
			out = append(out, e)
		}
	}
	return out
}

// eventually asks cond in the test player's region until it holds.
func eventually(t *testing.T, d *world.Dimension, what string, cond func(r *world.Region) bool) {
	t.Helper()
	ok := false
	for end := time.Now().Add(testwait.Limit); !ok && time.Now().Before(end); {
		onRegion(d, func(r *world.Region) { ok = cond(r) })
	}
	if !ok {
		t.Fatal(what)
	}
}

// TestSelectorSeesOtherRegions finds the entities of another region, the nearest first, by
// distance, count and box, as BDS's one list of a level does.
func TestSelectorSeesOtherRegions(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	farCows(t, p, d, 9.5, 2.5, 5.5)
	eventually(t, d, "the far cows are not found", func(r *world.Region) bool { return len(cowsOf(p, r)) == 3 })
	onRegion(d, func(r *world.Region) {
		list := cowsOf(p, r)
		for i := range list {
			if list[i].seen == nil || OnSource(&CommandBlockSource{h: p.s, r: r}, list[i]) {
				t.Error("a cow of another region is handed out as one of this")
			}
			if i > 0 && list[i-1].position()[0] > list[i].position()[0] {
				t.Error("not the nearest first")
			}
		}
		if n := len(cowsOf(p, r, command.SelectorArg{Key: "c", Value: "2"})); n != 2 {
			t.Errorf("c=2 found %d", n)
		}
		if n := len(cowsOf(p, r, command.SelectorArg{Key: "r", Value: "100"})); n != 0 {
			t.Errorf("r=100 found %d", n)
		}
		at := []command.SelectorArg{{Key: "x", Value: "3202"}, {Key: "y", Value: "-50"}, {Key: "z", Value: "3208"}}
		if n := len(cowsOf(p, r, append(at, command.SelectorArg{Key: "r", Value: "1"})...)); n != 1 {
			t.Errorf("r=1 round a far point found %d, want 1", n)
		}
		if n := len(cowsOf(p, r, append(at, command.SelectorArg{Key: "dx", Value: "4"})...)); n != 2 {
			t.Errorf("a far box found %d, want 2", n)
		}
	})
}

// TestCommandsReachOtherRegions kills, moves and changes entities of another region: each is
// done there once, and one killed is not found again meanwhile.
func TestCommandsReachOtherRegions(t *testing.T) {
	t.Parallel()
	p, d := commandWorld(t)
	farCows(t, p, d, 2.5, 5.5)
	eventually(t, d, "the far cows are not found", func(r *world.Region) bool { return len(cowsOf(p, r)) == 2 })
	ran := make(chan bool, 1)
	onRegion(d, func(r *world.Region) {
		list := cowsOf(p, r)
		Kill(list[0])
		if n := len(cowsOf(p, r)); n != 1 {
			t.Errorf("%d cows found right after killing one of 2", n)
		}
		c := NewContextSource(&CommandBlockSource{h: p.s, r: r, d: d}).WithExecutor(list[1])
		if c.RunOnExecutor(func(c *ContextSource) {
			e, ok := c.Executor().(EntityTarget)
			ran <- ok && OnSource(c, e) && SourceRegion(c) == e.e.Region() && SourceRegion(c) != r
		}) {
			t.Error("a command as a cow of another region ran in this one")
		}
		list[1].Teleport(p.s, nil, mgl32.Vec3{4.5, -50, 8.5}, world.Rotation{})
	})
	if !<-ran {
		t.Error("the command did not run where its cow is")
	}
	eventually(t, d, "the cow did not come", func(r *world.Region) bool {
		list := cowsOf(p, r)
		return len(list) == 1 && list[0].seen == nil
	})
}
