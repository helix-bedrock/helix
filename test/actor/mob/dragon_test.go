package mob_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/internal/inside"
)

// testDragon is a dragon with a flat node graph at height 70 and no world.
func testDragon(crystals int32) (mob.Inside, mob.DragonInside) {
	m, in := mob.InsideMob(inside.Open(), mob.Bare{})
	d := mob.InsideDragon(inside.Open(), m, crystals)
	for i := range d.Nodes {
		d.Nodes[i] = behavior.Pos{X: int32(i) * 10, Y: 70, Z: 0} // node i sits at x = 10i
	}
	in.Body.AirSpeed = 0.6
	return in, d
}

// TestDragonPathFollowsLinks checks every step of a found path is a link of the graph and
// that it ends at the goal, then the final point.
func TestDragonPathFollowsLinks(t *testing.T) {
	_, d := testDragon(10)
	final := behavior.Pos{X: 1, Y: 2, Z: 3}
	got := d.Path(nil, 0, 23, final, true)
	if len(got) < 3 {
		t.Fatalf("path too short: %v", got)
	}
	if got[len(got)-1] != final || got[len(got)-2] != d.Nodes[23] || got[0] != d.Nodes[0] {
		t.Fatalf("path ends wrong: %v", got)
	}
	idx := func(p behavior.Pos) int { return int(p.X / 10) }
	for i := 1; i < len(got)-1; i++ {
		a, b := idx(got[i-1]), idx(got[i])
		if !d.Links(a, b) {
			t.Fatalf("step %d: node %d does not link to %d", i, a, b)
		}
	}
}

// TestDragonPathSkipsOuterRingWithoutCrystals checks no outer ring node is used once the
// crystals are gone.
func TestDragonPathSkipsOuterRingWithoutCrystals(t *testing.T) {
	_, d := testDragon(0)
	got := d.Path(nil, 12, 23, behavior.Pos{}, false)
	if len(got) == 0 {
		t.Fatal("no path")
	}
	for _, p := range got {
		if int(p.X/10) < d.MiddleRing {
			t.Fatalf("outer ring node in path %v", got)
		}
	}
	if d.ClosestNode(115, 70, 0) != d.MiddleRing {
		t.Fatal("closest node is not the first middle ring node without crystals")
	}
}

// TestDragonFliesToTarget checks the flight brings the dragon near its fly target.
func TestDragonFliesToTarget(t *testing.T) {
	in, d := testDragon(10)
	in.Body.Pos = behavior.Vec3{X: 0, Y: 100, Z: 0}
	target := behavior.Vec3{X: 40, Y: 90, Z: 40}
	d.View.SetFlyTarget(target)
	start := dragonDist(in.Body.Pos, target)
	best := start
	for range 400 {
		d.Fly()
		best = min(best, dragonDist(in.Body.Pos, target))
	}
	if best > 10 {
		t.Fatalf("closest approach %.1f from %.1f", best, start)
	}
}

// dragonDist is the distance between two points.
func dragonDist(a, b behavior.Vec3) float32 {
	return float32(math.Hypot(math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y)), float64(a.Z-b.Z)))
}

// TestDragonSounds checks a flying dragon flaps once per wing beat and growls when its
// timer runs out, and that a sitting or silent one does not growl.
func TestDragonSounds(t *testing.T) {
	in, d := testDragon(10)
	count := func() (flaps, growls int) {
		for _, o := range in.Queued() {
			if o.Kind == mob.QueuedSound && int(o.Data) == mob.SoundFlap {
				flaps++
			} else if o.Kind == mob.QueuedSound && int(o.Data) == mob.SoundMad {
				growls++
			}
		}
		return flaps, growls
	}
	*d.Growl = 2
	for range 100 { // standing still the wing beats 0.2 a tick: 20 beats
		d.Sounds()
	}
	if f, g := count(); f != 20 || g != 1 {
		t.Fatalf("flying: %d flaps, %d growls; want 20, 1", f, g)
	}
	in.ClearQueued()
	*d.Growl = 0
	in.Flags.Set(behavior.FlagSitting, true)
	for range 10 {
		d.Sounds()
	}
	if _, g := count(); g != 0 || *d.Growl != 0 {
		t.Fatalf("sitting: %d growls, timer %d", g, *d.Growl)
	}
	in.Flags.Set(behavior.FlagSitting, false)
	in.Flags.Set(behavior.FlagSilent, true)
	in.ClearQueued()
	for range 10 {
		d.Sounds()
	}
	if f, g := count(); f != 0 || g != 0 {
		t.Fatalf("silent: %d flaps, %d growls", f, g)
	}
}

// TestDragonPartBoxesCentred checks the sitting dragon's head, neck, body and wing boxes
// are centred half its height above its feet, so its head is not in the block it sits on.
func TestDragonPartBoxesCentred(t *testing.T) {
	in, d := testDragon(10)
	in.Body.Height = 4
	in.Body.Pos = behavior.Vec3{X: 0.5, Y: 64, Z: 0.5}
	in.Flags.Set(behavior.FlagSitting, true)
	for _, c := range []struct {
		name     string
		box      behavior.Box
		min, max float32
	}{
		{"head", d.Head(), 64.5, 65.5},
		{"neck", d.Neck(), 63.5, 66.5},
		{"body", d.Body(), 64.5, 67.5},
		{"wing", d.Wing(1), 66.5, 69.5},
	} {
		if c.box.Min.Y != c.min || c.box.Max.Y != c.max {
			t.Errorf("%s: y %v to %v, want %v to %v", c.name, c.box.Min.Y, c.box.Max.Y, c.min, c.max)
		}
	}
}
