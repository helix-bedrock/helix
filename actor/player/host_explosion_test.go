package player

import (
	"testing"

	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
)

// blastWorld is a real flat world with TNT's game rules on.
func blastWorld(t *testing.T) (*Player, *world.Dimension) {
	t.Helper()
	p, d := apiWorld(t, func(*Setup) {})
	p.s.ruleSet.Load().TNTExplodes, p.s.ruleSet.Load().DoTileDrops = true, true
	ticket := d.KeepLoaded(world.Radius(0, 0, 3), true)
	t.Cleanup(ticket.Release)
	return p, d
}

// surface returns the first air above the ground at x, z.
func surface(r *world.Region, air uint32, x, z int) int { return regiontest.Surface(r, air, x, z) }
