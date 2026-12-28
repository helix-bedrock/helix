package dragon_test

import (
	"math"
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob/dragon"
)

// flat is a node graph at height 70 whose node i sits at x = 10i.
func flat() *dragon.Graph {
	g := &dragon.Graph{Built: true, Loaded: true}
	for i := range g.Nodes {
		g.Nodes[i] = behavior.Pos{X: int32(i) * 10, Y: 70, Z: 0}
	}
	return g
}

// TestPathFollowsLinks checks every step of a found path is a link of the graph and that it ends at
// the goal, then the final point.
func TestPathFollowsLinks(t *testing.T) {
	g := flat()
	final := behavior.Pos{X: 1, Y: 2, Z: 3}
	got := g.Path(nil, 0, 23, final, true, 10)
	if len(got) < 3 {
		t.Fatalf("path too short: %v", got)
	}
	if got[len(got)-1] != final || got[len(got)-2] != g.Nodes[23] || got[0] != g.Nodes[0] {
		t.Fatalf("path ends wrong: %v", got)
	}
	for i := 1; i < len(got)-1; i++ {
		a, b := int(got[i-1].X/10), int(got[i].X/10)
		if !dragon.Linked(a, b) {
			t.Fatalf("step %d: node %d does not link to %d", i, a, b)
		}
	}
}

// TestPathSkipsOuterRingWithoutCrystals checks no outer ring node is used once the crystals are gone.
func TestPathSkipsOuterRingWithoutCrystals(t *testing.T) {
	g := flat()
	got := g.Path(nil, 12, 23, behavior.Pos{}, false, 0)
	if len(got) == 0 {
		t.Fatal("no path")
	}
	for _, p := range got {
		if int(p.X/10) < dragon.MiddleRing {
			t.Fatalf("outer ring node in path %v", got)
		}
	}
	if g.Closest(115, 70, 0, 0) != dragon.MiddleRing {
		t.Fatal("closest node is not the first middle ring node without crystals")
	}
}

// TestFliesToTarget checks the flight brings the dragon near its target.
func TestFliesToTarget(t *testing.T) {
	f := dragon.NewFlight()
	b := dragon.Body{Pos: behavior.Vec3{Y: 100}}
	target := behavior.Vec3{X: 40, Y: 90, Z: 40}
	start := apart(b.Pos, target)
	best := start
	for range 400 {
		f.Fly(&b, target, 0.6)
		best = min(best, apart(b.Pos, target))
	}
	if best > 10 {
		t.Fatalf("closest approach %.1f from %.1f", best, start)
	}
}

// apart is the distance between two points.
func apart(a, b behavior.Vec3) float32 {
	return float32(math.Hypot(math.Hypot(float64(a.X-b.X), float64(a.Y-b.Y)), float64(a.Z-b.Z)))
}

// TestVoice checks a flying dragon flaps once per wing beat and growls when its timer runs out, and
// that a sitting one does not growl and a silent one makes no sound.
func TestVoice(t *testing.T) {
	v := dragon.NewVoice()
	count := func(ticks int, sitting, silent bool) (flaps, growls int) {
		for range ticks {
			f, g := v.Sounds(sitting, silent, nil)
			if f {
				flaps++
			}
			if g {
				growls++
			}
			v.Beat(behavior.Vec3{}, behavior.Vec3{}, sitting, false)
		}
		return flaps, growls
	}
	// Standing still the wing beats 0.2 a tick, and the first growl comes after 100 ticks.
	if f, g := count(100, false, false); f != 20 || g != 0 {
		t.Fatalf("flying: %d flaps, %d growls; want 20, 0", f, g)
	}
	if _, g := count(10, true, false); g != 0 {
		t.Fatalf("sitting: %d growls", g)
	}
	if f, g := count(10, false, true); f != 0 || g != 0 {
		t.Fatalf("silent: %d flaps, %d growls", f, g)
	}
	if _, g := count(1, false, false); g != 1 {
		t.Fatalf("%d growls on the tick its timer runs out, want 1", g)
	}
}

// TestPartBoxesCentred checks the sitting dragon's head, neck, body and wing boxes are centred half
// its height above its feet, so its head is not in the block it sits on.
func TestPartBoxesCentred(t *testing.T) {
	past := dragon.NewHistory()
	p := dragon.Pose{Pos: behavior.Vec3{X: 0.5, Y: 64, Z: 0.5}, Height: 4, Sitting: true, Past: &past}
	for _, c := range []struct {
		name     string
		box      behavior.Box
		min, max float32
	}{
		{"head", p.Head(), 64.5, 65.5},
		{"neck", p.Neck(), 63.5, 66.5},
		{"body", p.Body(), 64.5, 67.5},
		{"wing", p.Wing(1), 66.5, 69.5},
	} {
		if c.box.Min.Y != c.min || c.box.Max.Y != c.max {
			t.Errorf("%s: y %v to %v, want %v to %v", c.name, c.box.Min.Y, c.box.Max.Y, c.min, c.max)
		}
	}
}

// TestLook checks the dragon looks along its rotation in flight and up by 45 degrees while it sits,
// whatever its pitch.
func TestLook(t *testing.T) {
	half := float32(math.Sqrt2 / 2)
	for _, c := range []struct {
		pitch float32
		sits  bool
		want  behavior.Vec3
	}{
		{want: behavior.Vec3{Z: 1}},
		{pitch: 45, want: behavior.Vec3{Y: -half, Z: half}},
		{sits: true, want: behavior.Vec3{Y: half, Z: half}},
		{pitch: 45, sits: true, want: behavior.Vec3{Y: half, Z: half}},
	} {
		if got := dragon.Look(0, c.pitch, c.sits); apart(got, c.want) > 1e-6 {
			t.Errorf("pitch %v, sitting %v: looks along %v, want %v", c.pitch, c.sits, got, c.want)
		}
	}
}

// TestBursts checks how a dying dragon's experience is shared out: a burst every fifth tick from tick
// 155 to its end, a small part each, and the last fifth, which together are all of it.
func TestBursts(t *testing.T) {
	for _, total := range []int32{500, 12000} {
		var sum, bursts int32
		for tick := int32(1); tick <= dragon.DeathTicks; tick++ {
			if dragon.BurstDue(tick) {
				if bursts++; bursts == 1 && tick != 155 {
					t.Errorf("first burst on tick %d, want 155", tick)
				}
				sum += dragon.Burst(total)
			}
		}
		if last := dragon.LastBurst(total); bursts != 10 || sum+last != total {
			t.Errorf("%d bursts and the last give %d, want 10 and %d", bursts, sum+last, total)
		}
	}
}

// TestNearest checks the crystal that heals is the nearest one, and none from 32 blocks on.
func TestNearest(t *testing.T) {
	all := []dragon.Crystal{{ID: 1, Pos: behavior.Vec3{X: 20}}, {ID: 2, Pos: behavior.Vec3{Z: -9}}, {ID: 3, Pos: behavior.Vec3{Y: 12}}}
	if c, ok := dragon.Nearest(all, behavior.Vec3{}); !ok || c.ID != 2 {
		t.Errorf("nearest is %d (%v), want 2", c.ID, ok)
	}
	if c, ok := dragon.Nearest(all, behavior.Vec3{X: 52}); ok {
		t.Errorf("crystal %d heals from 32 blocks", c.ID)
	}
}

// TestFirstPart checks that a flight hits the part it meets first, and nothing between the parts.
func TestFirstPart(t *testing.T) {
	var boxes [dragon.PartCount]behavior.Box
	at := map[behavior.Box]float64{}
	enters := func(b behavior.Box) (float64, bool) { a, ok := at[b]; return a, ok }
	for i := range boxes {
		boxes[i].Max.X = float32(i)
	}
	if _, _, met := dragon.FirstPart(&boxes, enters); met {
		t.Error("met a part that is not in the way")
	}
	at[boxes[dragon.PartBody]], at[boxes[dragon.PartHead]] = 0.25, 0.5
	if part, a, met := dragon.FirstPart(&boxes, enters); !met || part != dragon.PartBody || a != 0.25 {
		t.Errorf("met part %d at %v %v, want the body at 0.25", part, a, met)
	}
}

// TestHit checks what hits deal, as measured on BDS 1.26.70.
func TestHit(t *testing.T) {
	for amount, want := range map[float32]float32{1: 1.25, 2: 1.5, 4: 2, 10: 3.5, 20: 6} {
		if got := dragon.Hit(dragon.PartBody, amount); got != want {
			t.Errorf("a hit of %v deals %v, want %v", amount, got, want)
		}
		if got := dragon.Hit(dragon.PartNeck, amount); got != amount {
			t.Errorf("a hit of %v on the neck deals %v", amount, got)
		}
	}
}

// TestHits checks where its wings and head reach and when damage sends it off.
func TestHits(t *testing.T) {
	b := behavior.Box{Max: behavior.Vec3{X: 1, Y: 1, Z: 1}}
	if got, want := dragon.WingReach(b), (behavior.Box{Min: behavior.Vec3{X: -4, Y: -4, Z: -4}, Max: behavior.Vec3{X: 5, Y: 1, Z: 5}}); got != want {
		t.Errorf("wings reach %v, want %v", got, want)
	}
	if got, want := dragon.BiteReach(b), (behavior.Box{Min: behavior.Vec3{X: -1, Y: -1, Z: -1}, Max: behavior.Vec3{X: 2, Y: 2, Z: 2}}); got != want {
		t.Errorf("head reaches %v, want %v", got, want)
	}
	if dragon.TakesOff(50, 200) || !dragon.TakesOff(51, 200) {
		t.Error("it takes off at another share than over a quarter of its health")
	}
}
