package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// TestEndGateway puts a player in an end gateway with an exit: in the End it lands in the
// middle of the exit block, one above it, and the gateway cools down for 20 ticks; anywhere
// else the gateway only ages. The saved age and exit come back on load.
func TestEndGateway(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	at, exit := cube.Pos{4, -1, 4}, cube.Pos{11, -2, 11}
	var g *EndGateway
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, at, blockname.EndGateway, nil)
		be, _ := r.BlockEntity(at)
		g, _ = be.(*EndGateway)
	})
	if g == nil {
		t.Fatal("no gateway block entity")
	}
	feet := mgl32.Vec3{4.5, -1, 4.5}
	runIn(t, d, func(r *world.Region) {
		g.SetExit(r, at, exit)
		p.teleportFeet(feet, p.entity.Rotation())
	})
	n := 0
	waitRegion(t, d, func(*world.Region) bool { n++; return n > 5 })
	// The region ticks the gateway and the player all along: both are read in its turn.
	runIn(t, d, func(*world.Region) {
		if got := p.entity.Position().Sub(mgl32.Vec3{0, eyeHeight, 0}); got != feet {
			t.Errorf("outside the End the player moved to %v", got)
		}
		if g.age < 5 {
			t.Errorf("age %d after 5 ticks, want it counting", g.age)
		}
		p.s.end = d
	})
	want := mgl32.Vec3{11.5, -1, 11.5}
	var cooldown int32
	waitRegion(t, d, func(*world.Region) bool {
		cooldown = g.cooldown
		return p.entity.Position().Sub(mgl32.Vec3{0, eyeHeight, 0}) == want
	})
	if cooldown <= 0 || cooldown > endGatewayCooldown {
		t.Errorf("cooldown %d after a trip, want up to %d", cooldown, endGatewayCooldown)
	}
	runIn(t, d, func(*world.Region) {
		back := p.s.loadEndGateway(g.SaveData(at))
		if back.age != g.age || back.exit != exit || back.findExit {
			t.Errorf("loaded age %d exit %v (find %v), want %d %v", back.age, back.exit, back.findExit, g.age, exit)
		}
	})
	if none := p.s.loadEndGateway(map[string]any{}); !none.findExit || none.age != 0 {
		t.Errorf("empty gateway: age %d, no exit %v; want 0 and true", none.age, none.findExit)
	}
}
