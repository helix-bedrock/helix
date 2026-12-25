package wither_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/world/cube"

	"github.com/helix-bedrock/helix/actor/mob/wither"
)

// health is the health of the withers here.
const health = 600

// ticksUntil counts the ticks until due reports true, at most a thousand.
func ticksUntil(due func() bool) int {
	for n := 1; n <= 1000; n++ {
		if due() {
			return n
		}
	}
	return 0
}

// TestVolleys checks skull selection and what follows successive armoured volleys: a charge 40 ticks
// after the first, a pause of 60 after the second.
func TestVolleys(t *testing.T) {
	b := wither.New(health)
	b.Aerial = false
	for round := range 2 {
		for shot := 1; shot <= 4; shot++ {
			if blue := b.Volley(); blue != (shot == 4) {
				t.Fatalf("round %d, shot %d: blue %t", round, shot, blue)
			}
		}
		if b.CanShoot(false) {
			t.Fatalf("round %d: it shoots on after a volley", round)
		}
		if round == 0 {
			if n := ticksUntil(b.Reaches); n != 40 || b.Cooldown != 0 {
				t.Fatalf("charge after %d ticks, pause %d", n, b.Cooldown)
			}
		}
	}
	if b.Reaches() || b.Cooldown != 60 {
		t.Fatalf("the second volley gives a pause of %d", b.Cooldown)
	}
}

// TestHurt checks that lost health speeds the shots up, and that it turns armoured once, at half health.
func TestHurt(t *testing.T) {
	b := wither.New(health)
	if b.Hurt(health-150, true) {
		t.Fatal("armoured over half health")
	}
	b.MiddleDue()
	ticksUntil(b.MiddleDue)
	if n := ticksUntil(b.MiddleDue); n != 10 {
		t.Errorf("%d ticks between shots after a sixth of its health", n)
	}
	if n := ticksUntil(b.Breaks); n != 20 {
		t.Errorf("blocks break after %d ticks", n)
	}
	if !b.Hurt(health/2, true) || b.Aerial || !b.Landing {
		t.Error("not armoured at half health")
	}
	if b.Hurt(health/2-1, true) {
		t.Error("armoured twice")
	}
}

// TestDeath checks how long its death takes and that its armour flickers faster and faster, every tick at its end.
func TestDeath(t *testing.T) {
	b := wither.New(health)
	b.Die()
	ticks, last, flicks := 0, 0, 0
	for {
		over, flickers := b.DieTick()
		ticks++
		if over {
			break
		}
		if flickers {
			last = ticks
			flicks++
		}
	}
	if ticks != wither.DeathTicks || last != ticks-1 || flicks < 50 {
		t.Errorf("dead after %d ticks, %d flickers, the last at %d", ticks, flicks, last)
	}
}

// TestSave checks that a wither comes back from its save as it was, and that one without a save is in
// the half its health says.
func TestSave(t *testing.T) {
	b := wither.New(health)
	b.Hurt(health/2, true)
	b.Spawn = 73
	data := map[string]any{}
	b.Save(data)
	c := wither.New(health)
	if c.Load(data, health/2) || c.Aerial || c.Spawn != 73 || c.Hurt(1, true) {
		t.Errorf("loaded as %+v", c)
	}
	b.Dying = 9
	b.Save(data)
	if !c.Load(data, 0) || c.Dying != 9 {
		t.Error("one saved as it died lives")
	}
	for _, h := range []float32{health, 1} {
		d := wither.New(health)
		if d.Load(nil, h); d.Aerial != (h == health) {
			t.Errorf("without a save at health %v: aerial %t", h, d.Aerial)
		}
	}
}

// TestCharge checks a charge: it runs along its aim for ten ticks, then stops and pauses.
func TestCharge(t *testing.T) {
	b := wither.New(health)
	b.WindUp()
	b.Aim(behavior.Vec3{X: 3, Z: 4})
	for range 20 {
		b.WoundUp(true)
	}
	var v behavior.Vec3
	for i := range 10 {
		if !b.Charging {
			t.Fatalf("no charge in tick %d", i)
		}
		if v = b.Fly(v, 0, wither.Course{}); i < 9 && (v.X != 1.2 || v.Z != 1.6) {
			t.Fatalf("tick %d: speed %v", i, v)
		}
	}
	if b.Charging || v.X != 0 || v.Z != 0 || b.Cooldown != 20 {
		t.Errorf("after the charge: speed %v, pause %d", v, b.Cooldown)
	}
}

// TestSkullBuilds is which placed skulls may complete a wither: only a wither skeleton's, and none in
// the two lowest layers of the dimension.
func TestSkullBuilds(t *testing.T) {
	for _, c := range []struct {
		name string
		y    int
		want bool
	}{
		{blockname.WitherSkeletonSkull, 70, true},
		{blockname.WitherSkeletonSkull, -62, true},
		{blockname.WitherSkeletonSkull, -63, false},
		{blockname.SkeletonSkull, 70, false},
	} {
		if got := wither.SkullBuilds(c.name, c.y, -64); got != c.want {
			t.Errorf("%s at %d: %t, want %t", c.name, c.y, got, c.want)
		}
	}
}

// TestParts builds withers every way round and checks that any skull completes them and that a block
// beside the bottom one stops it.
func TestParts(t *testing.T) {
	soul := func(name string) bool { return name == blockname.SoulSand }
	mid := cube.Pos{4, 70, -3}
	for _, c := range []struct {
		down, arm cube.Face
		yaw       float32
	}{
		{cube.FaceDown, cube.FaceEast, 0},
		{cube.FaceDown, cube.FaceSouth, 90},
		{cube.FaceUp, cube.FaceEast, 0},
		{cube.FaceNorth, cube.FaceUp, 0},
	} {
		body := mid.Side(c.down)
		feet := body.Side(c.down)
		world := map[cube.Pos]string{body: blockname.SoulSand, feet: blockname.SoulSand}
		skulls := []cube.Pos{mid, mid.Side(c.arm), mid.Side(c.arm.Opposite())}
		for _, p := range skulls {
			world[p] = blockname.WitherSkeletonSkull
		}
		world[body.Side(c.arm)], world[body.Side(c.arm.Opposite())] = blockname.SoulSand, blockname.SoulSand
		at := func(p cube.Pos) string {
			if n, ok := world[p]; ok {
				return n
			}
			return blockname.Air
		}
		for _, p := range skulls {
			parts, yaw, ok := wither.Parts(at, soul, p)
			if !ok || parts[0] != mid || parts[6] != feet || yaw != c.yaw {
				t.Errorf("down %v, arm %v, skull %v: %v, yaw %v, %t", c.down, c.arm, p, parts, yaw, ok)
			}
		}
		world[feet.Side(c.arm)] = blockname.Stone
		if _, _, ok := wither.Parts(at, soul, mid); ok {
			t.Errorf("down %v, arm %v: built beside a stone", c.down, c.arm)
		}
	}
}
