package village

import (
	"github.com/google/uuid"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/internal/inside"
	"github.com/helix-bedrock/helix/world"
)

// InsideManager is a manager's private state for the engine's own tests. A plugin that changed it could lose
// villages or leave beds claimed by nobody, so it is not public.
type InsideManager struct {
	// Removed are the villages removed since the last save, whose keys the next save deletes.
	Removed *[]uuid.UUID
	// Settle makes a village of one bed and the dweller that has claimed it.
	Settle func(dweller behavior.ID, bed *Def) *Village
	// Claims counts a village's dwellers and the claims on its beds.
	Claims func(v *Village) (dwellers, beds int)
	// DropInactive removes a village's dwellers that are gone at tick now, and reports whether any was.
	DropInactive func(r *world.Region, v *Village, now int64) bool
}

// Inside gives the engine's tests the manager's private state; nil without a valid key. Runs: before the manager
// runs, or on the region that runs it.
func (m *Manager) Inside(k inside.Key) *InsideManager {
	if !k.Valid() {
		return nil
	}
	return &InsideManager{
		Removed: &m.removed,
		Settle: func(dweller behavior.ID, bed *Def) *Village {
			p := &POI{Def: bed, owners: []behavior.ID{dweller}}
			mem := &member{id: dweller}
			mem.pois[bed.Kind] = p
			v := &Village{members: []*member{mem}}
			v.pois[bed.Kind] = []*POI{p}
			m.byDweller[dweller] = v
			return v
		},
		Claims: func(v *Village) (dwellers, beds int) {
			for _, p := range v.pois[Bed] {
				beds += len(p.owners)
			}
			return len(v.members), beds
		},
		DropInactive: m.dropInactive,
	}
}
