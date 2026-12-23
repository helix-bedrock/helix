package player

import (
	"slices"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// RunConsoleAndWait is RunConsole for the console itself, on a goroutine of its own. A command
// that picks targets or works on blocks holds the regions of the dimensions it needs until it is
// done (world.Dimension.Hold), so @e finds every entity and every answer is returned.
// Runs: never on a region or inside another command, which would wait for itself.
func (h *Host) RunConsoleAndWait(line string) *command.Output {
	src := &ConsoleSource{h: h, waits: true}
	defer src.release()
	return h.commands.Execute(src, line)
}

// hold keeps the regions of d from ticking until the command ends, so it may work on them. It
// returns nil for a console that does not wait, and once d closes.
func (c *ConsoleSource) hold(d *world.Dimension) *world.Held {
	if !c.waits || d == nil {
		return nil
	}
	if c.held == nil {
		// Two commands holding dimensions in a different order would wait for each other.
		c.h.consoleHold.Lock()
		c.held = map[*world.Dimension]*world.Held{}
	}
	held, asked := c.held[d]
	if !asked {
		if held, _ = d.Hold(); held != nil {
			c.h.runQueuedIn(held)
		}
		c.held[d] = held
	}
	return held
}

// runQueuedIn runs what earlier commands asked of the players of the regions held, so a command
// sees what the one before it did.
func (h *Host) runQueuedIn(held *world.Held) {
	for _, p := range h.Online() {
		if r := p.State().Region; r != nil && slices.Contains(held.Regions(), r) && p.entity != nil && p.entity.Region() == r {
			p.runQueued()
		}
	}
}

// release lets the regions held for the command tick again.
func (c *ConsoleSource) release() {
	if c.held == nil {
		return
	}
	for _, held := range c.held {
		if held != nil {
			held.Release()
		}
	}
	c.held = nil
	c.h.consoleHold.Unlock()
}

// sourceConsole is the console that typed a source's command, nil for another origin.
func sourceConsole(src command.Source) *ConsoleSource {
	if c, ok := src.(*ContextSource); ok {
		src = c.origin
	}
	c, _ := src.(*ConsoleSource)
	return c
}

// selectorSight is where a selector looks for entities.
type selectorSight struct {
	// regions are read and changed at once.
	regions []*world.Region
	// others has it look at the other regions' entities as those last wrote them down.
	others bool
}

// sourceSight is where a source's selector looks: the region its command runs on and, written
// down, every other, or for the console that waits every region, held. Runs: the source's
// region.
func sourceSight(src command.Source, sel command.Selector) selectorSight {
	c := sourceConsole(src)
	return selectorSight{regions: sourceRegions(src, sel), others: c == nil || !c.waits}
}

// sourceRegions are the regions whose entities and players' items a source's selector looks at:
// the one its command runs on, or for the console every region, held, of its dimension or, for a
// selector with no distance or box, of all of them, as with BDS. Runs: the source's region.
func sourceRegions(src command.Source, sel command.Selector) []*world.Region {
	c := sourceConsole(src)
	if c == nil || !c.waits {
		if r := SourceRegion(src); r != nil {
			return []*world.Region{r}
		}
		return nil
	}
	if sel.Kind != "e" && len(sel.Items) == 0 {
		return nil
	}
	dim := SourceDimension(src)
	f := newSelectorFilter(sel, dim, src.Position())
	var out []*world.Region
	for _, d := range [...]*world.Dimension{c.h.overworld, c.h.nether, c.h.end} {
		if d == nil || f.elsewhere(d) {
			continue
		}
		if held := c.hold(d); held != nil {
			out = append(out, held.Regions()...)
		}
	}
	return out
}

// RunsOn reports whether a source's command may work on p at once: p is on the region the
// command runs on, or the console holds p's. Otherwise use Player.Run. Runs: the source's region.
func RunsOn(src command.Source, p *Player) bool {
	r := p.State().Region
	if r == nil {
		return false
	}
	if SourceRegion(src) == r {
		return true
	}
	if c := sourceConsole(src); c != nil {
		// The hold may have to wait for a tick that moves p to another region.
		if held := c.hold(r.Dimension()); held != nil {
			return p.entity != nil && p.State().Region == p.entity.Region() && slices.Contains(held.Regions(), p.entity.Region())
		}
	}
	return false
}

// RunAtBlock runs fn on the region that holds the block at pos, for a command whose source
// runs on no region (the console, or an /execute it typed), with a source that runs there. It
// reports false, fn not run, for a source that has a region of its own and for a place no
// region holds. When the console does not wait (Host.RunConsole), fn runs at the region's next
// tick and its answer is dropped.
func RunAtBlock(src command.Source, out *command.Output, pos cube.Pos, fn func(src command.Source, out *command.Output)) bool {
	d, console := SourceDimension(src), sourceConsole(src)
	if d == nil || console == nil || SourceRegion(src) != nil {
		return false
	}
	c := NewContextSource(src)
	chunk := mcdb.ChunkPos{int32(pos[0] >> 4), int32(pos[2] >> 4)} //nolint:gosec // typed coordinates out of range name a chunk nobody holds
	if held := console.hold(d); held != nil {
		r, ok := held.RegionAt(chunk)
		if ok {
			c.runOn = r
			fn(c, out)
		}
		return ok
	}
	return d.RunIfLoaded(chunk, func(r *world.Region) {
		c.runOn = r
		fn(c, &command.Output{})
	})
}

// RunAtLoaded is RunAtBlock for a command that needs the chunk of pos there: false, fn not run,
// when the console holds the region and the chunk is not loaded.
func RunAtLoaded(src command.Source, out *command.Output, pos cube.Pos, fn func(src command.Source, out *command.Output)) bool {
	loaded := true
	return RunAtBlock(src, out, pos, func(src command.Source, out *command.Output) {
		if loaded = SourceRegion(src).ChunkLoaded(chunkPosOf(pos[0], pos[2])); loaded {
			fn(src, out)
		}
	}) && loaded
}
