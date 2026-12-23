package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/world"
)

// TestBoatLeash ties a boat to a player with a lead, saves it with the holder, pulls it
// towards the player past the hard distance, and unties it with an empty use.
func TestBoatLeash(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	pp := p.entity.Position()
	b := loadSavedBoat(t, p, d, mgl32.Vec3{pp[0] + 1, pp[1], pp[2]}, nil)
	me := behavior.ID(p.entity.UniqueID())
	if p.flush == nil {
		p.flush = func() {}
	}
	onRegion(d, func(*world.Region) {
		p.Inventory().SetItem(int(p.inventory.held), ItemStack{Name: itemname.Lead, Count: 1})
		b.use(p)
		if b.leashHolder != me || p.riding {
			t.Fatalf("holder %v (want %v), riding %v", b.leashHolder, me, p.riding)
		}
		saved, ok := b.saveEntity(b.entity)
		if !ok || saved.Data[mobKeyLeasher] != int64(me) {
			t.Errorf("saved leasher %v", saved.Data[mobKeyLeasher])
		}
		// Past the hard distance the lead pulls it towards the holder.
		b.entity.Apply(world.Movement{Pos: pp.Add(mgl32.Vec3{6, 0, 0}), Rot: b.entity.Rotation(), Tick: b.entity.Tick()})
		b.motion.vel = mgl32.Vec3{}
	})
	onRegion(d, func(r *world.Region) {
		b.leashTick(r, b.entity)
		if b.motion.vel[0] >= 0 {
			t.Errorf("not pulled towards the holder: vel %v", b.motion.vel)
		}
		// The holder's use with an empty hand takes the lead off.
		p.Inventory().SetItem(int(p.inventory.held), ItemStack{})
		b.use(p)
		if b.leashHolder != behavior.NoID {
			t.Errorf("still tied to %v", b.leashHolder)
		}
	})
}

// TestBoatLeashBreaks breaks a boat's lead past the max distance.
func TestBoatLeashBreaks(t *testing.T) {
	t.Parallel()
	p, d := apiWorldOf(t, func(*Setup) {}, true)
	pp := p.entity.Position()
	b := loadSavedBoat(t, p, d, mgl32.Vec3{pp[0] + 1, pp[1], pp[2]}, nil)
	onRegion(d, func(r *world.Region) {
		b.setLeashHolder(behavior.ID(p.entity.UniqueID()))
		b.entity.Apply(world.Movement{Pos: pp.Add(mgl32.Vec3{boatLeashMax + 1, 0, 0}), Rot: b.entity.Rotation(), Tick: b.entity.Tick()})
		b.leashTick(r, b.entity)
		if b.leashHolder != behavior.NoID {
			t.Errorf("lead held past the max distance")
		}
	})
}
