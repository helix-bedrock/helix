package vanilla_test

import (
	"context"
	"testing"
	"time"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/internal/servertest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestBlocksFromConsole fills a chest from the console, and saves and loads a structure from the console, there and in another dimension,
// where the load waits for its area, and deletes it. BDS 1.26.70 gave the same answers.
func TestBlocksFromConsole(t *testing.T) {
	s, _ := servertest.Run(t, servertest.Config(t))
	h := s.Host()
	defer h.Overworld().KeepLoaded(world.Radius(0, 0, 32), true).Release()
	answer := func(line, want string) {
		t.Helper()
		out := s.RunCommandAndWait(line)
		if out == nil || len(out.Messages()) != 1 || out.Messages()[0].Text != want {
			t.Fatalf("%s: got %+v, want %s", line, out, want)
		}
	}
	block := func(d *world.Dimension, pos cube.Pos) (name string) {
		done := make(chan struct{})
		if !d.RunIfLoaded(world.ChunkPos(int32(pos[0]), int32(pos[2])), func(r *world.Region) {
			defer close(done)
			if b, ok := r.Block(pos, 0); ok {
				name = h.Registry().Blocks.Name(b)
			}
		}) {
			return ""
		}
		<-done
		return name
	}
	wait := func(what string, ok func() bool) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		for !ok() {
			select {
			case <-ctx.Done():
				t.Fatal(what, "never came")
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	wait("the ground", func() bool { return s.RunCommandAndWait("setblock 1 100 1 emerald_block").Messages()[0].Success })
	answer("structure save con 1 100 1 1 100 1", messagekey.CommandsStructureSaveSuccess)
	answer("structure load con 4 100 4", messagekey.CommandsStructureLoadSuccess)
	answer("execute positioned 6 100 6 run structure load con ~ ~ ~", messagekey.CommandsStructureLoadSuccess)
	for _, pos := range []cube.Pos{{4, 100, 4}, {6, 100, 6}} {
		if got := block(h.Overworld(), pos); got != blockname.EmeraldBlock {
			t.Errorf("%v holds %q", pos, got)
		}
	}
	answer("execute in nether run structure load con 4 100 4", messagekey.CommandsStructureLoadQueued)
	defer h.Nether().KeepLoaded(world.Radius(0, 0, 32), true).Release()
	wait("the load in the Nether", func() bool { return block(h.Nether(), cube.Pos{4, 100, 4}) == blockname.EmeraldBlock })
	answer("setblock 8 100 8 chest", messagekey.CommandsSetblockSuccess)
	answer("replaceitem block 8 100 8 slot.container 2 stone 5", messagekey.CommandsReplaceitemSuccess)
	answer("structure delete con", messagekey.CommandsStructureDeleteSuccess)
	answer("structure load con 4 100 4", messagekey.CommandsStructureNotFound)
}
