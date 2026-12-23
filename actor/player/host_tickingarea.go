package player

import (
	"sync"

	"github.com/google/uuid"
	"github.com/helix-bedrock/helix/game/tickingarea"
	"github.com/helix-bedrock/helix/world"
)

// tickingAreas is the world's ticking areas with the holds that keep their chunks loaded and
// ticked, with or without players, as BDS's ticking area manager does.
type tickingAreas struct {
	// areas is the world's list, never nil once the host started.
	areas *tickingarea.Areas
	// mu guards holds.
	mu sync.Mutex
	// holds keeps each area's chunks, by the area's ID.
	holds map[uuid.UUID]*world.AreaHold
}

// setUpTickingAreas takes the world's list of areas; their chunks are held from HoldTickingAreas on.
func (h *Host) setUpTickingAreas(areas *tickingarea.Areas) {
	if areas == nil {
		areas, _ = tickingarea.Load(nil)
	}
	h.ticking.areas = areas
}

// HoldTickingAreas holds the chunks of every area the world has saved. Call it once, when all that
// brings a chunk to life is hooked up (entities, block entities, redstone): a chunk that loads before
// that keeps its mobs and containers asleep. An area of a dimension that is not open waits in the
// list. An idle server without areas holds nothing and costs nothing per tick. Runs: anywhere.
func (h *Host) HoldTickingAreas() {
	for _, a := range h.ticking.areas.All() {
		h.holdTickingArea(a)
	}
}

// holdTickingArea holds the chunks of a, if its dimension is open.
func (h *Host) holdTickingArea(a tickingarea.Area) {
	d := h.dimension(a.Dimension)
	if d == nil {
		return
	}
	hold := d.NewAreaHold(world.HolderTickingArea)
	hold.MoveBox(a.MinX, a.MinZ, a.MaxX, a.MaxZ)
	h.ticking.mu.Lock()
	defer h.ticking.mu.Unlock()
	if h.ticking.holds == nil {
		h.ticking.holds = map[uuid.UUID]*world.AreaHold{}
	}
	h.ticking.holds[a.ID] = hold
}

// TickingAreas is the world's ticking areas, which /tickingarea changes. Runs: anywhere.
func (h *Host) TickingAreas() *tickingarea.Areas { return h.ticking.areas }

// AddTickingArea adds a ticking area and starts keeping its chunks loaded and ticked. Runs:
// anywhere.
func (h *Host) AddTickingArea(a tickingarea.Area) tickingarea.Area {
	a = h.ticking.areas.Add(a)
	h.holdTickingArea(a)
	return a
}

// RemoveTickingAreas removes the ticking areas drop reports true for and lets their chunks
// go; it returns them. Runs: anywhere.
func (h *Host) RemoveTickingAreas(drop func(tickingarea.Area) bool) []tickingarea.Area {
	gone := h.ticking.areas.Remove(drop)
	h.ticking.mu.Lock()
	defer h.ticking.mu.Unlock()
	for _, a := range gone {
		if hold := h.ticking.holds[a.ID]; hold != nil {
			hold.Release()
			delete(h.ticking.holds, a.ID)
		}
	}
	return gone
}
