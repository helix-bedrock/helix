package player_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol/packet"
)

// TestDispensedArmourSound fires a golden chestplate at an armour stand, which makes gold's
// equip sound as well as the dispenser's click.
func TestDispensedArmourSound(t *testing.T) {
	t.Parallel()
	s := newShearScene(t)
	s.Freeze()
	s.spawn(t, entityname.ArmorStand, "", mgl32.Vec3{})
	log := &regiontest.PacketLog{}
	v := s.Dim.AddViewer(log.Add, func() {})
	defer v.Close()
	v.Move(world.ChunkPos(8, 8), 2)
	regiontest.WaitZone(t, v)
	s.Run(func(r *world.Region) {
		s.Host.ChestAt(r, s.at).Inventory(r).SetItem(0, player.ItemStack{Name: itemname.GoldenChestplate, Count: 1})
		s.fire(r)
	})
	s.WaitTicks(t, 3)
	heard := map[string]string{}
	for _, e := range regiontest.Sent[*packet.LevelSoundEvent](log) {
		heard[e.SoundType] = e.EntityType
	}
	if got, ok := heard[packet.SoundEventEquipGold]; !ok || got != entityname.ArmorStand {
		t.Errorf("heard %v", heard)
	}
	if _, ok := heard[packet.SoundEventBlockClick]; !ok {
		t.Errorf("no click: %v", heard)
	}
}
