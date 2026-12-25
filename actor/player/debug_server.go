package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/block/circuit"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/helix/world"
)

// debugServer is what the debug views read of the server.
type debugServer interface {
	// Blocks are the block states.
	Blocks() *registry.Blocks
	// Shapes are the blocks' boxes.
	Shapes() shape.Shapes
	// Circuits are the questions the redstone views ask.
	Circuits() debugCircuits
	// LookBlock is the first block a look from from along dir meets within reach blocks, with
	// its state and distance; false for none.
	LookBlock(r *world.Region, from, dir mgl32.Vec3, reach float32) (cube.Pos, uint32, float32, bool)
	// Rain and Thunder are how strong the weather is, 0 to 1.
	Rain(r *world.Region) float32
	Thunder(r *world.Region) float32
	// SkyDarken is how many levels of sky light the time and weather take.
	SkyDarken(r *world.Region) int32
	// BiomeName is the biome at pos; false when it is not loaded.
	BiomeName(r *world.Region, pos cube.Pos) (string, bool)
	// MeanTPS is the mean ticks per second over every region.
	MeanTPS() float64
	// TickTimes are the tick times of every region.
	TickTimes() world.TickTimeStats
}

// debugCircuits is what the redstone views ask the circuits; a nil one is not answered.
type debugCircuits struct {
	// IsComponent reports whether a block state is one redstone deals with, for the
	// redstone debug view. Nil means none is.
	IsComponent func(block uint32) bool
	// Signal is the strength of the circuit part at pos, -1 for none: what an armour
	// stand takes its pose from.
	Signal func(r *world.Region, pos cube.Pos) int32
	// Links calls in for each circuit part feeding the one at pos and out for each it
	// feeds, false when pos has none (circuit.Ticker.Links), for the redstone debug view.
	// Nil means no links are shown.
	Links func(r *world.Region, pos cube.Pos, in, out circuit.LinkFn) bool
	// Changes gives the circuit parts of r that changed in its last evaluation, in order,
	// with a count of the evaluations recorded and the region tick of that one
	// (circuit.Ticker.Changes), for the redstone ticks debug view. Nil means none is shown.
	Changes func(r *world.Region) (changes []circuit.PartChange, round uint64, tick int64)
}

// debugViewer is the player the views draw for, as it stands this tick.
type debugViewer struct {
	// server answers what the views ask.
	server debugServer
	// entity is the player's entity, viewer what the region sends it.
	entity *world.Entity
	viewer *world.Viewer
	// feet is where the player stands.
	feet mgl32.Vec3
}

// hostViews is the debugServer of a host.
type hostViews struct{ *Host }

// Blocks implements debugServer.
func (h hostViews) Blocks() *registry.Blocks { return h.reg.Blocks }

// Shapes implements debugServer.
func (h hostViews) Shapes() shape.Shapes { return h.shapes() }

// Circuits implements debugServer.
func (h hostViews) Circuits() debugCircuits {
	c := &h.circuits
	return debugCircuits{IsComponent: c.IsComponent, Signal: c.Signal, Links: c.Links, Changes: c.Changes}
}

// LookBlock implements debugServer.
func (h hostViews) LookBlock(r *world.Region, from, dir mgl32.Vec3, reach float32) (cube.Pos, uint32, float32, bool) {
	return h.lookBlock(r, from, dir, reach)
}

// MeanTPS implements debugServer: the mean over every region of every open dimension, the
// scheduler's rate with none. Runs: anywhere.
func (h hostViews) MeanTPS() float64 {
	sum, n := 0.0, 0
	for _, d := range [...]*world.Dimension{h.overworld, h.nether, h.end} {
		if d == nil {
			continue
		}
		ds, dn := d.SumTPS()
		sum, n = sum+ds, n+dn
	}
	if n == 0 {
		return world.MaxTPS
	}
	return sum / float64(n)
}

// debugViewer is the player as the debug views see it. Runs: the player's region.
func (p *Player) debugViewer() debugViewer {
	return debugViewer{server: hostViews{p.s}, entity: p.entity, viewer: p.viewer, feet: p.feet()}
}
