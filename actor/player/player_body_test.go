package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
)

// TestPlayerBoxPerPose checks that explosions and mobs both see the player's one box, in
// its current pose, as BDS does: 1.8 high standing, 1.49 sneaking, 0.6 swimming, crawling or
// gliding, and 0.2 each way asleep.
func TestPlayerBoxPerPose(t *testing.T) {
	t.Parallel()
	p, _ := meleeScene(t)
	for _, c := range []struct {
		flags         uint8
		asleep        bool
		width, height float32
	}{
		{0, false, 0.6, 1.8},
		{1 << MoveSneaking, false, 0.6, 1.49},
		{1 << MoveSwimming, false, 0.6, 0.6},
		{1<<MoveCrawling | 1<<MoveSneaking, false, 0.6, 0.6},
		{1 << MoveGliding, false, 0.6, 0.6},
		{0, true, 0.2, 0.2},
	} {
		p.move.flags, p.sleep.asleep = c.flags, c.asleep
		check := func(what string, lo, hi mgl32.Vec3) {
			if !near(hi[0]-lo[0], c.width) || !near(hi[1]-lo[1], c.height) || !near(lo[1], p.feet()[1]) {
				t.Errorf("%s, flags %b, asleep %v: box %v to %v, want %v wide and %v high from the feet", what, c.flags, c.asleep, lo, hi, c.width, c.height)
			}
		}
		lo, hi, _ := p.BlastBox()
		check("explosion", lo, hi)
		b := playerActor{p}.Box()
		check("mob", mglVec(b.Min), mglVec(b.Max))
		if got, want := p.AttachPos(AttachBody)[1]-p.feet()[1], c.height/2; !near(got, want) {
			t.Errorf("flags %b, asleep %v: body point %v above the feet, want %v", c.flags, c.asleep, got, want)
		}
	}
}

// BenchmarkPlayerBox measures the player's box as mobs ask for it.
func BenchmarkPlayerBox(b *testing.B) {
	a := playerActor{testPlayer(b)}
	a.p.entity = &world.Entity{}
	b.ReportAllocs()
	for b.Loop() {
		_ = a.Box()
	}
}

// TestUnderWaterPerPose checks that a player's head is under water by its eyes in its current
// pose, below the water's surface, as BDS does: in a block of water one deep a standing player's
// is not, a swimming or sleeping one's is, and in shallow flowing water a swimmer's is under it
// only while the surface is above its eyes.
func TestUnderWaterPerPose(t *testing.T) {
	t.Parallel()
	p, d, y := waterRow(t)
	for _, c := range []struct {
		x, up float32
		flags uint8
		want  bool
	}{
		{4.5, 0, 0, false},
		{4.5, 0, 1 << MoveSneaking, false},
		{4.5, 0, 1 << MoveSwimming, true},
		{4.5, -0.9, 1 << MoveSneaking, true},
		{4.5, -0.9, 0, true},
		{6.5, 0.3, 1 << MoveSwimming, true},
		{6.5, 0.5, 1 << MoveSwimming, false},
	} {
		var got bool
		onRegion(d, func(*world.Region) {
			p.entity.Apply(world.Movement{Pos: positionAt(mgl32.Vec3{c.x, float32(y) + c.up, 4.5}), Tick: p.entity.Tick()})
			p.move.flags = c.flags
			got = p.underWater()
		})
		if got != c.want {
			t.Errorf("x %v, %v up, flags %b: %v, want %v", c.x, c.up, c.flags, got, c.want)
		}
	}
}
