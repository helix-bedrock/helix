package attach_test

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// itemWatch is a plugin that notes every item that enters the world.
type itemWatch struct {
	helix.Plugin
	mu sync.Mutex
	// items are how many of each item came out at each lane.
	items map[int]map[string]int
}

func newItemWatch() *itemWatch { return &itemWatch{items: map[int]map[string]int{}} }

func (w *itemWatch) Info() helix.Info {
	return helix.Info{Name: "watch", Description: "A test.", Version: "1.0.0"}
}

func (w *itemWatch) Setup(s *helix.Setup) error {
	return player.OnItemSpawn(s.Player, func(e *player.ItemSpawnEvent) {
		w.mu.Lock()
		defer w.mu.Unlock()
		lane := int(e.Pos[2]) / holderLaneWidth
		if w.items[lane] == nil {
			w.items[lane] = map[string]int{}
		}
		w.items[lane][e.Item.Stack().Name] += int(e.Item.Stack().Count)
		e.Cancel()
	}, player.Normal)
}

// take returns what came out since the last take.
func (w *itemWatch) take() map[int]map[string]int {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := w.items
	w.items = map[int]map[string]int{}
	return out
}

// holderLaneWidth is how far the blocks of TestHoldersGone stand apart, so no blast reaches the next.
const holderLaneWidth = 8

// TestHoldersGone blows up, clears, destroys, fills and pushes each block that keeps items, and compares what
// comes out, and where the block is after a push, with BDS 1.26.70, measured.
func TestHoldersGone(t *testing.T) {
	w := newItemWatch()
	s, _ := servertest.Run(t, servertest.Config(t, w))
	d := s.Host().Overworld()
	ticket := d.KeepLoaded(world.Radius(16, 64, 80), true)
	defer ticket.Release()
	emerald := func(n uint8) player.ItemStack { return player.ItemStack{Name: itemname.Emerald, Count: n} }
	book, beef := player.ItemStack{Name: itemname.WritableBook, Count: 1}, player.ItemStack{Name: itemname.Beef, Count: 1}
	inChest := func(r *world.Region, pos cube.Pos) { s.Host().ChestAt(r, pos).Inventory(r).SetItem(0, emerald(3)) }
	up := ` ["facing_direction"=1]`
	// kept is what the block holds; it comes out of a blast and a broken block unless lost is set, and of a
	// block that a command replaces only with spills.
	blocks := []struct {
		name, states string
		put          func(r *world.Region, pos cube.Pos)
		kept         map[string]int
		lost, spills bool
		// pushed says a piston moves the block with what it holds, instead of breaking it; noSelf that the
		// block itself does not drop.
		pushed, noSelf bool
		// stays says setting the same block again leaves what it holds.
		stays bool
	}{
		{name: blockname.Lectern, put: func(r *world.Region, pos cube.Pos) { l, _ := player.LecternAt(r, pos); l.SetBook(r, pos, book) }, kept: map[string]int{itemname.WritableBook: 1}, lost: true, pushed: true},
		{name: blockname.Frame, states: up, put: func(r *world.Region, pos cube.Pos) { f, _ := player.FrameAt(r, pos); f.Put(r, pos, emerald(1)) }, kept: map[string]int{itemname.Emerald: 1}, stays: true},
		{name: blockname.GlowFrame, states: up, put: func(r *world.Region, pos cube.Pos) { f, _ := player.FrameAt(r, pos); f.Put(r, pos, emerald(1)) }, kept: map[string]int{itemname.Emerald: 1}, stays: true},
		{name: blockname.OakShelf, put: func(r *world.Region, pos cube.Pos) { h, _ := player.ShelfAt(r, pos); h.SetItem(r, pos, 1, emerald(3)) }, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
		{name: blockname.ChiseledBookshelf, put: func(r *world.Region, pos cube.Pos) { b, _ := player.BookshelfAt(r, pos); b.SetItem(r, pos, 4, book) }, kept: map[string]int{itemname.WritableBook: 1}, pushed: true, noSelf: true},
		{name: blockname.DecoratedPot, put: func(r *world.Region, pos cube.Pos) {
			p, _ := player.DecoratedPotAt(r, pos)
			p.SetItem(r, pos, emerald(3))
		}, kept: map[string]int{itemname.Emerald: 3}, spills: true, stays: true},
		{name: blockname.Campfire, put: func(r *world.Region, pos cube.Pos) { c, _ := player.CampfireAt(r, pos); c.SetItem(r, pos, 2, beef) }, kept: map[string]int{itemname.Beef: 1}, spills: true, noSelf: true, stays: true},
		{name: blockname.UndyedShulkerBox, put: inChest, kept: map[string]int{itemname.Emerald: 3}, lost: true},
		{name: blockname.Chest, put: inChest, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
		{name: blockname.Crafter, put: inChest, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
		{name: blockname.BrewingStand, put: inChest, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
		{name: blockname.Barrel, put: inChest, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
		{name: blockname.Hopper, put: inChest, kept: map[string]int{itemname.Emerald: 3}, pushed: true},
	}
	const x, y = 40, 100
	run := func(fn func(r *world.Region)) { regiontest.Run(d, mcdb.ChunkPos{x >> 4, 0}, fn) }
	servertest.WaitFor(t, "chunks", func() (ok bool) {
		run(func(r *world.Region) {
			ok = true
			for i := range len(blocks) {
				ok = ok && r.ChunkLoaded(world.ChunkPos(x, int32(i*holderLaneWidth))) //nolint:gosec // small
			}
		})
		return ok
	})
	cmd := func(f string, a ...any) {
		if o := s.RunCommandAndWait(fmt.Sprintf(f, a...)); o != nil && o.Failed() {
			t.Fatalf("%s: %v", fmt.Sprintf(f, a...), o.Messages())
		}
	}
	pos := func(i int) cube.Pos { return cube.Pos{x, y, i*holderLaneWidth + holderLaneWidth/2} }
	// A sprint runs exactly n ticks; a region that is behind skips world ticks, so waiting for the clock
	// would give a slow machine fewer than the pistons need.
	wait := func(n int64) {
		ran := make(chan world.SprintResult, 1)
		if err := d.Scheduler().Sprint(n, func(res world.SprintResult) { ran <- res }); err != nil {
			t.Fatal(err)
		}
		if res := <-ran; !res.Complete {
			t.Fatalf("ran %d of %d ticks", res.Ran, n)
		}
	}
	build := func() {
		for i, b := range blocks {
			p := pos(i)
			run(func(r *world.Region) {
				floor, _ := s.Host().Registry().Blocks.Block(blockname.Bedrock)
				for dx := -2; dx <= 2; dx++ {
					r.SetBlock(cube.Pos{x + dx, y, p[2]}, 0, s.Host().Registry().Blocks.Air())
				}
				r.SetBlock(p.Side(cube.FaceDown), 0, floor)
			})
			cmd("setblock %d %d %d %s%s", x, y, p[2], strings.TrimPrefix(b.name, "minecraft:"), b.states)
			run(func(r *world.Region) { b.put(r, p) })
		}
		w.take()
	}
	compare := func(how string, want func(i int) map[string]int, onlyKept ...bool) {
		t.Helper()
		got := w.take()
		for i, b := range blocks {
			g := got[i]
			// What a campfire leaves beside its food is its own loot.
			delete(g, itemname.Charcoal)
			if len(onlyKept) > 0 {
				delete(g, b.name)
			}
			if e := want(i); !maps.Equal(g, e) {
				t.Errorf("%s %s: %v came out, want %v", how, b.name, g, e)
			}
		}
	}
	broken := func(i int) map[string]int {
		b := blocks[i]
		want := map[string]int{}
		if !b.lost {
			maps.Copy(want, b.kept)
		}
		if !b.noSelf {
			want[b.name]++
		}
		return want
	}
	replaced := func(i int) map[string]int {
		if blocks[i].spills {
			return blocks[i].kept
		}
		return nil
	}

	build()
	run(func(r *world.Region) {
		for i := range blocks {
			s.Host().Explode(r, player.NewExplosion(mgl32.Vec3{x + 0.5, y + 1.5, float32(pos(i)[2]) + 0.5}, 3))
		}
	})
	// Whether the block itself drops from a blast is a matter of chance.
	compare("blast", func(i int) map[string]int {
		want := broken(i)
		delete(want, blocks[i].name)
		return want
	}, true)

	build()
	for i := range blocks {
		cmd("setblock %d %d %d air", x, y, pos(i)[2])
	}
	compare("setblock", replaced)

	build()
	for i := range blocks {
		cmd("fill %d %d %d %d %d %d stone", x, y, pos(i)[2], x, y, pos(i)[2])
	}
	compare("fill", replaced)

	build()
	run(func(r *world.Region) {
		for i := range blocks {
			b, _ := r.Block(pos(i), 0)
			if s.Host().PlaceCommandBlock(r, pos(i), b) {
				t.Errorf("setting %s again changed it", blocks[i].name)
			}
		}
	})
	compare("setblock again", func(int) map[string]int { return nil })
	for i := range blocks {
		cmd("setblock %d %d %d air destroy", x, y, pos(i)[2])
	}
	compare("destroy after it was set again", func(i int) map[string]int {
		want := broken(i)
		if !blocks[i].stays {
			for name := range blocks[i].kept {
				delete(want, name)
			}
		}
		return want
	})

	build()
	cmd("setblock %d %d %d stone", x, y+3, pos(0)[2])
	saved := make(chan error, 1)
	run(func(r *world.Region) {
		s.Host().SaveStructureFrom(r, "gone", cube.Pos{x, y + 3, pos(0)[2]}, [3]int32{1, 1, 1}, player.StructureSave{IncludeBlocks: true}, func(err error) { saved <- err })
	})
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	template, err := s.Host().Structure("gone")
	if err != nil {
		t.Fatal(err)
	}
	run(func(r *world.Region) {
		for i := range blocks {
			s.Host().LoadStructureAt(r, template, pos(i), player.StructureLoad{IncludeBlocks: true, Integrity: 100})
		}
	})
	wait(3)
	compare("structure", replaced)

	build()
	for i := range blocks {
		cmd("setblock %d %d %d air destroy", x, y, pos(i)[2])
	}
	compare("destroy", broken)

	build()
	for i := range blocks {
		cmd(`setblock %d %d %d piston ["facing_direction"=4]`, x-1, y, pos(i)[2])
	}
	wait(3)
	for i := range blocks {
		cmd("setblock %d %d %d redstone_block", x-2, y, pos(i)[2])
	}
	wait(12)
	compare("piston", func(i int) map[string]int {
		if blocks[i].pushed {
			return nil
		}
		return broken(i)
	})
	for i := range blocks {
		cmd("setblock %d %d %d air destroy", x+1, y, pos(i)[2])
	}
	compare("destroy after the push", func(i int) map[string]int {
		if blocks[i].pushed {
			return broken(i)
		}
		return nil
	})
}
