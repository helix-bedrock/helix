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
