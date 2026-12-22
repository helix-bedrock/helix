package player

import (
	"time"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// consoleWait is the longest a console command waits for the region it runs on: far over a
// tick, so only a server that stops or hangs reaches it.
const consoleWait = 5 * time.Second

// RunConsoleAndWait is RunConsole for the console itself, on a goroutine of its own: a command
// that works on blocks waits for the region that holds them, so its answer is returned too.
// Runs: never on a region, which would wait for itself.
func (h *Host) RunConsoleAndWait(line string) *command.Output {
	return h.commands.Execute(&ConsoleSource{h: h, waits: true}, line)
}

// RunAtBlock runs fn on the region that holds the block at pos, for a command whose source
// runs on no region (the console, or an /execute it typed), with a source that runs there. It
// reports false, fn not run, for a source that has a region of its own and for a place no
// region holds. The answer reaches out only when the console waits (Host.RunConsoleAndWait);
// otherwise fn runs at the region's next tick and its answer is dropped.
func RunAtBlock(src command.Source, out *command.Output, pos cube.Pos, fn func(src command.Source, out *command.Output)) bool {
	d := SourceDimension(src)
	if d == nil || SourceRegion(src) != nil {
		return false
	}
	c, answer, done := NewContextSource(src), &command.Output{}, make(chan struct{})
	console, ok := c.origin.(*ConsoleSource)
	if !ok {
		return false
	}
	chunk := mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)} //nolint:gosec // typed coordinates out of range name a chunk nobody holds
	if !d.RunIfLoaded(chunk, func(r *world.Region) {
		defer close(done)
		c.runOn = r
		fn(c, answer)
	}) {
		return false
	}
	if !console.waits {
		return true
	}
	late := time.NewTimer(consoleWait)
	defer late.Stop()
	select {
	case <-done:
		out.Append(answer)
	case <-late.C:
	}
	return true
}
