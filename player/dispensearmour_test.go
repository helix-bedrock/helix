package player

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestDispensedArmourSound fires a golden chestplate at an armour stand, which makes gold's
// equip sound as well as the dispenser's click.
func TestDispensedArmourSound(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	freeze(s.d)
	s.spawn(t, entityname.ArmorStand, "", mgl32.Vec3{})
	log := &packetLog{}
	v := s.d.AddViewer(log.add, func() {})
	defer v.Close()
	v.Move(world.ChunkPos(8, 8), 2)
	waitZone(t, v)
	onRegion(s.d, func(r *world.Region) {
		s.p.s.chestAt(r, s.at).Inventory(r).SetItem(0, ItemStack{Name: itemname.GoldenChestplate, Count: 1})
		s.fire(r)
	})
	waitTicks(t, s.d, 3)
	heard := map[string]string{}
	for _, e := range log.soundsIn() {
		heard[e.SoundType] = e.EntityType
	}
	if got, ok := heard[packet.SoundEventEquipGold]; !ok || got != entityname.ArmorStand {
		t.Errorf("heard %v", heard)
	}
	if _, ok := heard[packet.SoundEventBlockClick]; !ok {
		t.Errorf("no click: %v", heard)
	}
}
