package player

import (
	"testing"

	"github.com/helix-bedrock/entity/behavior"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// TestShulker sticks a shulker to a stone floor, checks its closed shell is armour 20 that
// arrows cannot get through, that fire moves it instead of hurting it, and that its face,
// block and peek survive a save.
func TestShulker(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	p.s.setUpMobs()
	freeze(d)
	onRegion(d, func(r *world.Region) { setNamed(t, p, r, cube.Pos{8, y, 8}, "minecraft:stone", nil) })
	o, ok := p.s.SpawnMobEvent(d, "minecraft:shulker", mgl32.Vec3{8.5, float32(y) + 1, 8.5}, 0, "")
	if !ok {
		t.Fatal("no shulker definition")
	}
	waitRegion(t, d, func(*world.Region) bool {
		if o.entity == nil || o.entity.Region() == nil {
			return false
		}
		_, _, attached, _, _ := o.m.ShulkerSave()
		return attached
	})
	onRegion(d, func(*world.Region) {
		face, pos, _, _, ok := o.m.ShulkerSave()
		if !ok || face != 0 {
			t.Errorf("stuck to face %d at %v, want the floor", face, pos)
		}
		// It peeks on its own: shut it for the closed checks.
		o.m.RestoreShulker(face, pos, true, 0)
		if a, ok := o.m.ShulkerArmor(); !ok || a != 20 || o.m.ShulkerOpen() {
			t.Errorf("closed armour %v %v", a, ok)
		}
		if v := o.armourShare(10, causeProjectile); v >= 10 {
			t.Errorf("armour 20 left a hit of 10 at %v", v)
		}
		hp := o.m.HealthValue()
		if o.TakeDamage(5, DamageSource{Cause: causeProjectile}) || o.m.HealthValue() != hp {
			t.Error("an arrow hurt a closed shulker")
		}
		if o.TakeDamage(5, DamageSource{Cause: 6}) || o.m.HealthValue() != hp {
			t.Error("fire hurt a shulker")
		}
	})

	// Fire teleports it, so in time it stands somewhere else.
	var start mgl32.Vec3
	onRegion(d, func(*world.Region) { start = o.entity.Position() })
	waitRegion(t, d, func(*world.Region) bool {
		if o.entity.Position() != start {
			return true
		}
		o.TakeDamage(1, DamageSource{Cause: 6})
		return false
	})

	var face uint8
	var pos behavior.Pos
	onRegion(d, func(r *world.Region) {
		face, pos, _, _, _ = o.m.ShulkerSave()
		saved, ok := o.saveEntity(o.entity)
		if !ok || saved.Data["AttachFace"] != face || saved.Data["Peek"] != uint8(0) {
			t.Fatalf("saved %v %v", saved.Data["AttachFace"], saved.Data["Peek"])
		}
		if at, _ := saved.Data["AttachPos"].([]int32); len(at) != 3 || at[0] != pos.X || at[1] != pos.Y || at[2] != pos.Z {
			t.Fatalf("saved AttachPos %v, want %v", saved.Data["AttachPos"], pos)
		}
		// A save read back gives a list of ints as []any.
		saved.Data["AttachPos"] = []any{pos.X, pos.Y, pos.Z}
		// The first one leaves: two shulkers in one block make one teleport away.
		o.Remove()
		if !p.s.loadEntity(r, mcdb.ChunkPos{}, chunk.Entity{ID: 77, Data: saved.Data}) {
			t.Fatal("did not load")
		}
	})
	waitRegion(t, d, func(r *world.Region) bool {
		for _, e := range r.AppendEntitiesIn(nil, -32, -32, 48, 48) {
			if m, ok := e.Owner().(*Mob); ok && e.UniqueID() == 77 {
				f2, p2, attached, _, _ := m.m.ShulkerSave()
				return attached && f2 == face && p2 == pos
			}
		}
		return false
	})
}

// TestShulkerBoxLidPushes opens a box facing up with an item on it: the lid lifts the item.
func TestShulkerBoxLidPushes(t *testing.T) {
	t.Parallel()
	p, d, y := cartWorld(t, "minecraft:stone", nil)
	pos := cube.Pos{8, y + 1, 8}
	var c *Chest
	onRegion(d, func(r *world.Region) {
		setNamed(t, p, r, pos, "minecraft:undyed_shulker_box", nil)
		c = p.s.chestAt(r, pos)
	})
	if c == nil {
		t.Fatal("no shulker box block entity")
	}
	it := p.s.SpawnItem(d, ItemStack{Name: "minecraft:stone", Count: 1}, mgl32.Vec3{8.5, float32(pos[1]) + 1, 8.5}, mgl32.Vec3{})
	onRegion(d, func(*world.Region) { c.facing, c.open = uint8(cube.FaceUp), true })
	waitRegion(t, d, func(*world.Region) bool { return it.entity.Position()[1] > float32(pos[1])+1.4 })
}
