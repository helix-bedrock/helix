package player

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/world"

	"github.com/helix-bedrock/helix-data/entityname"
)

const (
	// eventImportantBlockDestroyed makes a piglin go for a player near it.
	eventImportantBlockDestroyed = "important_block_destroyed_event"
	// importantBlockReach is how far from the destroyed vehicle, on each axis, piglins notice.
	importantBlockReach = 16
)

// importantBlockDestroyed matches BDS when a chest minecart or a boat with a chest is destroyed
// at pos: the grown piglins around run their important-block event, whoever destroyed it. BDS
// does it for no block, and not for brutes. Runs: owner of r.
func (s *Host) importantBlockDestroyed(r *world.Region, pos mgl32.Vec3) {
	const n = importantBlockReach
	sc := s.scratch()
	defer sc.done()
	// Look a little wider than the box: entity positions are their feet, not their box.
	sc.list = r.AppendActorsTouching(sc.list, pos.Sub(mgl32.Vec3{n, n, n}), pos.Add(mgl32.Vec3{n, n, n}), 2)
	for _, e := range sc.list {
		o, ok := e.Owner().(*Mob)
		if !ok || o.gone || o.m.Type() != entityname.Piglin || o.m.Flag(behavior.FlagBaby) {
			continue
		}
		o.m.RunEvent(eventImportantBlockDestroyed)
	}
}
