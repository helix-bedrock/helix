package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// TestHookPassesOwnMount checks a hook cast down by a rider flies past what they ride, and hooks the same mob once
// they are off it.
func TestHookPassesOwnMount(t *testing.T) {
	t.Parallel()
	p, d := ownerWorld(t)
	p.s.setUpMobs()
	at := p.entity.Position()
	var o *Mob
	onRegion(d, func(*world.Region) { o, _ = p.s.SpawnMobEvent(d, entityname.Horse, at, 0, "") })
	if o == nil {
		t.Fatal("no horse")
	}
	onRegion(d, func(r *world.Region) {
		h := &FishingHook{s: p.s, owner: p, vel: mgl32.Vec3{0, -1, 0}, gravity: true}
		from := at.Add(mgl32.Vec3{0, 2, 0})
		h.entity = r.Dimension().AddEntity(h.config(p.s.newUniqueID(), p.s.runtimeIDs.Add(1), from, h.rot))
		p.vehicle = o
		if h.hitCheck(r, from); h.target != nil {
			t.Error("the hook caught what its angler rides")
		}
		p.vehicle, h.target = nil, nil
		if h.hitCheck(r, from); h.target != Living(o) {
			t.Errorf("the hook caught %v, want the horse", h.target)
		}
	})
}
