// Package piglin is what piglins and zombified piglins do by numbers of their own: the throw of
// bartered loot, the zombified piglins nether portals spawn, and how far piglins notice a chest
// vehicle being destroyed, as BDS has them.
//
// API: internal (one mob's own numbers; actor/mob is the way to a piglin).
package piglin

import "github.com/go-gl/mathgl/mgl32"

const (
	// ThrowTime is the throw time of a barter item; it has no pick-up delay.
	ThrowTime = 5

	// PortalOdds is the size of the roll a nether portal block's random tick makes (PortalSpawns).
	PortalOdds = 2000
	// portalUp is how far above the block it stands on BDS puts a zombified piglin a portal
	// spawns.
	portalUp = 1.1

	// EventImportantBlock makes a piglin go for a player near it.
	EventImportantBlock = "important_block_destroyed_event"
	// ImportantBlockReach is how far from the destroyed vehicle, on each axis, piglins notice.
	ImportantBlockReach = 16
)

// PortalSpawns reports whether a portal block's roll, 0 to PortalOdds, spawns a zombified piglin:
// one below the difficulty (1 easy, 2 normal, 3 hard). Each portal block rolls on its own, so a
// bigger portal spawns more often.
func PortalSpawns(roll, difficulty int32) bool { return roll < difficulty }

// PortalSpot is where the zombified piglin of a portal stands, floor being the lowest corner of the
// block under the portal: one and a half blocks out from it, across the portal's plane.
func PortalSpot(floor mgl32.Vec3, alongZ bool) mgl32.Vec3 {
	spot := floor.Add(mgl32.Vec3{0.5, portalUp, 0.5})
	if alongZ {
		spot[0]++
	} else {
		spot[2]++
	}
	return spot
}
