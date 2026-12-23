package player_test

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/internal/regiontest"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/mcdb"
)

// TestEquipSounds asks for the sound of every vanilla armour piece: each has its material's
// own, and only a head or a carved pumpkin has the generic one.
func TestEquipSounds(t *testing.T) {
	t.Parallel()
	combat, err := data.ItemCombatData()
	if err != nil {
		t.Fatal(err)
	}
	items := regtest.Vanilla(t).Items
	_, host := playertest.OpenHost(t, nil)
	seen := 0
	for name := range combat.Armor {
		it, ok := items.ByName(name)
		if !ok || !it.Wearable || int(it.ArmorSlot) > mob.EquipFeet-mob.EquipHead || it.BodyArmor {
			continue
		}
		seen++
		if host.EquipSound(name) == packet.SoundEventEquipGeneric {
			t.Errorf("%s plays the generic sound", name)
		}
	}
	if seen == 0 {
		t.Error("no armour checked")
	}
	for name, want := range map[string]string{
		itemname.TurtleHelmet:      packet.SoundEventEquipLeather,
		itemname.GoldenBoots:       packet.SoundEventEquipGold,
		itemname.CopperLeggings:    packet.SoundEventEquipCopper,
		itemname.Elytra:            packet.SoundEventEquipElytra,
		blockname.CarvedPumpkin:    packet.SoundEventEquipGeneric,
		itemname.LeatherHorseArmor: packet.SoundEventEquipGeneric,
	} {
		if got := host.EquipSound(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// TestArmourMovedSounds puts armour on by hand in the inventory, as a command does and as a
// mob's goal does: each new piece sounds once, at the height of its slot, and the same piece
// again, a block on the head and taking armour off are silent.
func TestArmourMovedSounds(t *testing.T) {
	t.Parallel()
	w := playertest.OpenFloor(t)
	p := w.Player
	w.Freeze()
	log := &regiontest.PacketLog{}
	v := w.Dim.AddViewer(log.Add, func() {})
	defer v.Close()
	v.Move(mcdb.ChunkPos{}, 2)
	regiontest.WaitZone(t, v)
	var feet mgl32.Vec3
	w.Run(func(*world.Region) { feet = p.Position() })
	o := w.Settled(t, entityname.ArmorStand)
	in := playertest.Mob(o)
	// heard runs fn and gives the equip sounds it made, with how far above base they were.
	heard := func(base float32, fn func()) (names []string, up []float32) {
		log.Reset()
		w.Run(func(*world.Region) { fn() })
		w.WaitTicks(t, 2)
		for _, e := range regiontest.Sent[*packet.LevelSoundEvent](log) {
			if strings.HasPrefix(e.SoundType, "armor.equip") {
				names, up = append(names, e.SoundType), append(up, e.Position[1]-base)
			}
		}
		return names, up
	}
	check := func(what string, names []string, up []float32, want string, at float32) {
		t.Helper()
		if want == "" && len(names) == 0 {
			return
		}
		if len(names) != 1 || names[0] != want || mgl32.Abs(up[0]-at) > 0.01 {
			t.Errorf("%s: heard %v at %v, want %q at %v", what, names, up, want, at)
		}
	}
	names, up := heard(feet[1], func() {
		p.Inventory().SetItem(0, player.ItemStack{Name: itemname.IronHelmet, Count: 1})
		a := &protocol.TakeStackRequestAction{}
		a.Count = 1
		a.Source = protocol.StackRequestSlotInfo{
			Container: protocol.FullContainerName{ContainerID: protocol.ContainerHotBar}, StackNetworkID: playertest.StackID(p.Inventory().Item(0)),
		}
		a.Destination = protocol.StackRequestSlotInfo{Container: protocol.FullContainerName{ContainerID: protocol.ContainerArmor}}
		r := w.In.StackRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{a}})
		if r.Status != protocol.ItemStackResponseStatusOK {
			t.Errorf("move refused: %+v", r)
		}
	})
	check("helmet by hand", names, up, packet.SoundEventEquipIron, 1.52)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, player.ItemStack{Name: itemname.GoldenChestplate, Count: 1}) })
	check("chestplate by command", names, up, packet.SoundEventEquipGold, 0.9)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, player.ItemStack{Name: itemname.GoldenChestplate, Count: 1}) })
	check("the same again", names, up, "", 0)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, player.ItemStack{}) })
	check("taken off", names, up, "", 0)

	var base float32
	w.Run(func(*world.Region) { base = o.Entity().Position()[1] })
	names, up = heard(base, func() { o.SetSlot(in.Brain, mob.EquipHead, behavior.Item{Name: itemname.GoldenHelmet, Count: 1}) })
	check("mob's helmet", names, up, packet.SoundEventEquipGold, 1.67875)
	names, up = heard(base, func() { in.Wear(mob.EquipFeet, player.ItemStack{Name: itemname.IronBoots, Count: 1}) })
	check("mob's boots", names, up, packet.SoundEventEquipIron, 0)
	names, up = heard(base, func() { in.Wear(mob.EquipHead, player.ItemStack{Name: blockname.Stone, Count: 1}) })
	check("stone on the head", names, up, "", 0)
}
