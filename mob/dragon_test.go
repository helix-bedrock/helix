package mob

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
)

// testDragon is a dragon with a flat node graph at height 70 and no world.
func testDragon(crystals int32) *Mob {
	m := &Mob{drag: &dragonState{turnSpeed: dragonTurnSpeed, heal: behavior.NoID, crystals: crystals, built: true, loaded: true}}
	for i := range m.drag.nodes {
		m.drag.nodes[i] = behavior.Pos{X: int32(i) * 10, Y: 70, Z: 0} // node i sits at x = 10i
	}
	m.body.AirSpeed = 0.6
	return m
}

// TestDragonPathFollowsLinks checks every step of a found path is a link of the graph and
// that it ends at the goal, then the final point.
func TestDragonPathFollowsLinks(t *testing.T) {
	m := testDragon(10)
	final := behavior.Pos{X: 1, Y: 2, Z: 3}
	got := m.dragonPath(nil, 0, 23, final, true)
	if len(got) < 3 {
		t.Fatalf("path too short: %v", got)
	}
	if got[len(got)-1] != final || got[len(got)-2] != m.drag.nodes[23] || got[0] != m.drag.nodes[0] {
		t.Fatalf("path ends wrong: %v", got)
	}
	idx := func(p behavior.Pos) int { return int(p.X / 10) }
	for i := 1; i < len(got)-1; i++ {
		a, b := idx(got[i-1]), idx(got[i])
		if dragonLinks[a]&(1<<b) == 0 {
			t.Fatalf("step %d: node %d does not link to %d", i, a, b)
		}
	}
}

// TestDragonPathSkipsOuterRingWithoutCrystals checks no outer ring node is used once the
// crystals are gone.
func TestDragonPathSkipsOuterRingWithoutCrystals(t *testing.T) {
	m := testDragon(0)
	got := m.dragonPath(nil, 12, 23, behavior.Pos{}, false)
	if len(got) == 0 {
		t.Fatal("no path")
	}
	for _, p := range got {
		if int(p.X/10) < dragonMiddle {
			t.Fatalf("outer ring node in path %v", got)
		}
	}
	if m.closestNode(115, 70, 0) != dragonMiddle {
		t.Fatal("closest node is not the first middle ring node without crystals")
	}
}

// TestDragonFliesToTarget checks the flight brings the dragon near its fly target.
func TestDragonFliesToTarget(t *testing.T) {
	m := testDragon(10)
	m.body.Pos = behavior.Vec3{X: 0, Y: 100, Z: 0}
	m.drag.target = behavior.Vec3{X: 40, Y: 90, Z: 40}
	start := dragonDist(m.body.Pos, m.drag.target)
	best := start
	for range 400 {
		m.dragonFly()
		best = min(best, dragonDist(m.body.Pos, m.drag.target))
	}
	if best > 10 {
		t.Fatalf("closest approach %.1f from %.1f", best, start)
	}
}

// dragonDist is the distance between two points.
func dragonDist(a, b behavior.Vec3) float32 {
	return nodeDist(behavior.Pos{X: int32(a.X), Y: int32(a.Y), Z: int32(a.Z)}, behavior.Pos{X: int32(b.X), Y: int32(b.Y), Z: int32(b.Z)})
}

// TestDragonSounds checks a flying dragon flaps once per wing beat and growls when its
// timer runs out, and that a sitting or silent one does not growl.
func TestDragonSounds(t *testing.T) {
	count := func(m *Mob) (flaps, growls int) {
		for _, o := range m.ops {
			if o.kind == opSound && o.n == soundFlap {
				flaps++
			} else if o.kind == opSound && o.n == soundMad {
				growls++
			}
		}
		return flaps, growls
	}
	m := testDragon(10)
	m.thinking = true
	m.drag.growl = 2
	for range 100 { // standing still the wing beats 0.2 a tick: 20 beats
		m.dragonSounds()
	}
	if f, g := count(m); f != 20 || g != 1 {
		t.Fatalf("flying: %d flaps, %d growls; want 20, 1", f, g)
	}
	m.ops = m.ops[:0]
	m.drag.growl = 0
	m.flags.Set(behavior.FlagSitting, true)
	for range 10 {
		m.dragonSounds()
	}
	if _, g := count(m); g != 0 || m.drag.growl != 0 {
		t.Fatalf("sitting: %d growls, timer %d", g, m.drag.growl)
	}
	m.flags.Set(behavior.FlagSitting, false)
	m.flags.Set(behavior.FlagSilent, true)
	m.ops = m.ops[:0]
	for range 10 {
		m.dragonSounds()
	}
	if f, g := count(m); f != 0 || g != 0 {
		t.Fatalf("silent: %d flaps, %d growls", f, g)
	}
}

// TestDragonPartBoxesCentred checks the sitting dragon's head, neck, body and wing boxes
// are centred half its height above its feet, so its head is not in the block it sits on.
func TestDragonPartBoxesCentred(t *testing.T) {
	m := testDragon(10)
	m.body.Height = 4
	m.body.Pos = behavior.Vec3{X: 0.5, Y: 64, Z: 0.5}
	m.flags.Set(behavior.FlagSitting, true)
	for _, c := range []struct {
		name     string
		box      behavior.Box
		min, max float32
	}{
		{"head", m.dragonPart(dragonHeadAhead, dragonHeadSize), 64.5, 65.5},
		{"neck", m.dragonPart(dragonNeckAhead, dragonNeckSize), 63.5, 66.5},
		{"body", m.dragonBodyBox(), 64.5, 67.5},
		{"wing", m.dragonWing(1), 66.5, 69.5},
	} {
		if c.box.Min.Y != c.min || c.box.Max.Y != c.max {
			t.Errorf("%s: y %v to %v, want %v to %v", c.name, c.box.Min.Y, c.box.Max.Y, c.min, c.max)
		}
	}
}
