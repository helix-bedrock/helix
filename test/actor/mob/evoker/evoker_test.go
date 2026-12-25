package evoker_test

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob/evoker"
)

// TestFang checks a fang bites once, on its third tick, and is gone on its last.
func TestFang(t *testing.T) {
	f := evoker.NewFang(0)
	var bites, last int
	for tick := 1; ; tick++ {
		if f.Bites() {
			if bites++; tick != 3 {
				t.Errorf("bites on tick %d, want 3", tick)
			}
		}
		if last = tick; !f.Tick() {
			break
		}
	}
	if bites != 1 || last != evoker.Life {
		t.Errorf("%d bites and gone on tick %d, want 1 and %d", bites, last, evoker.Life)
	}
	if got := evoker.NewFang(5); got.Left != 5 {
		t.Errorf("a fang made for 5 ticks has %d", got.Left)
	}
}

// TestBite checks what a bite reaches: past the fang's sides, not above it, and no box that only meets it.
func TestBite(t *testing.T) {
	b := evoker.Bite(behavior.Vec3{Y: 64})
	for _, c := range []struct {
		name   string
		lo, hi behavior.Vec3
		want   bool
	}{
		{"on it", behavior.Vec3{X: -0.3, Y: 64, Z: -0.3}, behavior.Vec3{X: 0.3, Y: 65.8, Z: 0.3}, true},
		{"beside it", behavior.Vec3{X: 0.6, Y: 64, Z: 0}, behavior.Vec3{X: 1.2, Y: 65, Z: 0.6}, true},
		{"too far", behavior.Vec3{X: 0.8, Y: 64, Z: 0}, behavior.Vec3{X: 1.4, Y: 65, Z: 0.6}, false},
		{"above", behavior.Vec3{X: 0, Y: 65, Z: 0}, behavior.Vec3{X: 1, Y: 66, Z: 1}, false},
		{"below, meeting it", behavior.Vec3{X: 0, Y: 63, Z: 0}, behavior.Vec3{X: 1, Y: 64, Z: 1}, false},
	} {
		if got := evoker.Bitten(b, c.lo, c.hi); got != c.want {
			t.Errorf("%s: bitten %v, want %v", c.name, got, c.want)
		}
	}
	if s := evoker.Scan(b); s.Min.X != b.Min.X-2 || s.Max.Z != b.Max.Z+2 || s.Min.Y != b.Min.Y {
		t.Errorf("looks for entities in %v around %v", s, b)
	}
}

// TestSpares checks an evoker spares illagers only.
func TestSpares(t *testing.T) {
	if !evoker.Spares([]string{"monster", "illager", "vindicator"}) || evoker.Spares([]string{"monster", "zombie"}) || evoker.Spares(nil) {
		t.Error("an evoker spares others than illagers")
	}
}
