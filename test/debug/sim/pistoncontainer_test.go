package sim_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// TestContainerWindowClosesWhenMovedOrBroken opens each kind of container for a bot, then
// pushes it with a piston or breaks it, and checks the server closes the bot's window at once
// with the window's own type, which the client needs to close it.
func TestContainerWindowClosesWhenMovedOrBroken(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	w, err := sim.Start(ctx, sim.Config{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	}()
	var lat sim.Latencies
	bot, err := sim.NewBot(ctx, w.Memory, "alpha", 1, &lat, packet.IDContainerOpen, packet.IDContainerClose)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = bot.Close() }()
	on := func(fn func(p *player.Player)) { t.Helper(); onPlayer(ctx, t, w, bot, fn) }
	blocks := w.Server.Registry().Blocks
	// place sets a block in its default state, with states changed, and tells its neighbours.
	place := func(r *world.Region, name string, states map[string]any, pos cube.Pos) {
		t.Helper()
		id, ok := blocks.Block(name)
		if !ok {
			t.Fatalf("no block %s", name)
		}
		all := map[string]any{}
		for k, v := range blocks.States(id) {
			all[k] = v
		}
		for k, v := range states {
			all[k] = v
		}
		if id, ok = blocks.StateID(name, all); !ok {
			t.Fatalf("no state %s %v", name, states)
		}
		r.SetBlock(pos, 0, id)
		r.UpdateNeighbours(pos)
	}
	var feet cube.Pos
	on(func(p *player.Player) { feet = world.BlockAt(p.Entity().Position()) })
	closes := 0
	// open places the container at pos and opens its window for the bot.
	open := func(name string, pos cube.Pos) {
		t.Helper()
		opens := len(bot.Received(packet.IDContainerOpen))
		on(func(p *player.Player) {
			r := p.Entity().Region()
			place(r, name, nil, pos)
			if !p.OpenContainer(r, w.Host.ChestAt(r, pos)) {
				t.Errorf("%s: not opened", name)
			}
		})
		eventually(t, name+" opened", func() bool { return len(bot.Received(packet.IDContainerOpen)) > opens })
	}
	// closed waits for the server's ContainerClose.
	closed := func(what string) {
		t.Helper()
		eventually(t, what+": window closed", func() bool { return len(bot.Received(packet.IDContainerClose)) > closes })
		got := bot.Received(packet.IDContainerClose)
		closes = len(got)
		// The client leaves a window up when told to close one of another type.
		opened := bot.Received(packet.IDContainerOpen)
		o := opened[len(opened)-1].(*packet.ContainerOpen)
		if c := got[len(got)-1].(*packet.ContainerClose); !c.ServerSide || c.WindowID != o.WindowID || c.ContainerType != o.ContainerType {
			t.Errorf("%s: close %+v, want window %d type %d server side", what, c, o.WindowID, o.ContainerType)
		}
		on(func(p *player.Player) {
			if _, _, _, ok := p.Window(); ok {
				t.Errorf("%s: the server still has the window open", what)
			}
		})
	}
	kinds := []string{
		blockname.Hopper, blockname.Chest, blockname.Barrel, blockname.Dispenser, blockname.Dropper,
		blockname.Furnace, blockname.BlastFurnace, blockname.Smoker, blockname.BrewingStand, blockname.Crafter,
	}
	for i, name := range kinds {
		// A row per kind: the container 3 east of the bot, a piston facing it east of that.
		at := feet.Add(cube.Pos{3, 0, 2*i - len(kinds)})
		open(name, at)
		on(func(p *player.Player) {
			r := p.Entity().Region()
			place(r, blockname.Piston, map[string]any{statename.FacingDirection: int32(5)}, at.Add(cube.Pos{1, 0, 0}))
			place(r, blockname.RedstoneBlock, nil, at.Add(cube.Pos{2, 0, 0}))
		})
		closed(name + " pushed")

		// Broken where it was set down.
		moved := at.Add(cube.Pos{-1, 0, 0})
		eventually(t, name+" set down", func() bool {
			var c *player.Chest
			on(func(p *player.Player) { c = w.Host.ChestAt(p.Entity().Region(), moved) })
			return c != nil
		})
		open(name, moved)
		on(func(p *player.Player) {
			r := p.Entity().Region()
			r.SetBlock(moved, 0, blocks.Air())
		})
		closed(name + " broken")
	}
}
