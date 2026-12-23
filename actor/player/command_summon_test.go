package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestSummonAtKinds has /ride summon lit TNT that is TNT, not a mob of its definition, and a boat that
// ignores the name given to it.
func TestSummonAtKinds(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	p.flush = func() {} // no client to flush to
	p.s.setUpMobs()
	at := mgl32.Vec3{5, 0, 5}
	runIn(t, d, func(r *world.Region) {
		cow, ok := p.s.newMob(entityname.Cow, at, 0, definition.InitSpawned, "")
		if !ok || !cow.spawnNow(r, SpawnCommand) {
			t.Error("no cow")
			return
		}
		target := EntityTarget{e: cow.entity}
		for _, typ := range []string{nameTNT, entityname.XpOrb, entityname.EnderCrystal} {
			made, ok := p.s.SummonAt(target, typ, "", "Bob")
			if e, isEntity := made.(EntityTarget); !ok || !isEntity || e.e != nil {
				t.Errorf("%s was summoned as a mob", typ)
			}
		}
		made, ok := p.s.SummonAt(target, entityname.Boat, "", "Bob")
		if !ok {
			t.Error("no boat")
			return
		}
		if b, isBoat := made.(EntityTarget).e.Owner().(*Boat); !isBoat || b.name != "" {
			t.Error("the boat took the name")
		}
	})
}
