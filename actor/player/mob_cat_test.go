package player

import (
	"testing"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestCatHits checks that cats and ocelots hit with the plain attack damage of their files.
func TestCatHits(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	for typ, want := range map[string]float32{entityname.Cat: 4, entityname.Ocelot: 3} {
		o := spawnSettled(t, p, d, typ)
		runIn(t, d, func(*world.Region) {
			if lo, hi, ok := o.m.AttackDamage(); !ok || lo != want || hi != want {
				t.Errorf("%s hits for %v to %v (%v), want %v", typ, lo, hi, ok, want)
			}
		})
	}
}
