package player

import (
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix-data/itemname"
)

// TestEquipSounds asks for the sound of every vanilla armour piece: each has its material's
// own, and only a head or a carved pumpkin has the generic one.
func TestEquipSounds(t *testing.T) {
	t.Parallel()
	p, _ := meleeScene(t)
	for name := range p.s.game.combat.armor {
		it, ok := p.s.reg.Items.ByName(name)
		if !ok || !it.Wearable || int(it.ArmorSlot) >= humanoidArmourSlots || it.BodyArmor {
			continue
		}
		if equipSound(name) == packet.SoundEventEquipGeneric {
			t.Errorf("%s plays the generic sound", name)
		}
	}
	for name, want := range map[string]string{
		"minecraft:turtle_helmet":       packet.SoundEventEquipLeather,
		"minecraft:golden_boots":        packet.SoundEventEquipGold,
		"minecraft:copper_leggings":     packet.SoundEventEquipCopper,
		"minecraft:elytra":              packet.SoundEventEquipElytra,
		"minecraft:carved_pumpkin":      packet.SoundEventEquipGeneric,
		"minecraft:leather_horse_armor": packet.SoundEventEquipGeneric,
	} {
		if got := equipSound(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

// TestArmourMovedSounds puts armour on by hand in the inventory, as a command does and as a
// mob's goal does: each new piece sounds once, at the height of its slot, and the same piece
// again, a block on the head and taking armour off are silent.
func TestArmourMovedSounds(t *testing.T) {
	t.Parallel()
	p, d := meleeScene(t)
	freeze(d)
	log := &packetLog{}
	v := d.AddViewer(log.add, func() {})
	defer v.Close()
	v.Move(world.ChunkPos(0, 0), 2)
	waitZone(t, v)
	var o *Mob
	var feet mgl32.Vec3
	onRegion(d, func(*world.Region) {
		feet = p.feet()
		o, _ = p.s.SpawnMobEvent(d, entityname.ArmorStand, p.entity.Position().Add(mgl32.Vec3{1.5, 0, 0}), 0, "")
	})
	waitTicks(t, d, 3)
	if o == nil {
		t.Fatal("no armour stand")
	}
	// heard runs fn and gives the equip sounds it made, with how far above base they were.
	heard := func(base float32, fn func()) (names []string, up []float32) {
		log.reset()
		onRegion(d, func(*world.Region) { fn() })
		waitTicks(t, d, 2)
		for _, e := range log.soundsIn() {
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
		p.inventory.main[0] = p.s.freshStack(ItemStack{Name: itemname.IronHelmet, Count: 1})
		r := p.stackRequest(protocol.ItemStackRequest{RequestID: -1, Actions: []protocol.StackRequestAction{
			take(1, slotInfo(containerHotbar, 0, p.inventory.main[0].netID), slotInfo(containerArmor, 0, 0)),
		}})
		if r.Status != protocol.ItemStackResponseStatusOK {
			t.Errorf("move refused: %+v", r)
		}
	})
	check("helmet by hand", names, up, packet.SoundEventEquipIron, 1.52)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, ItemStack{Name: itemname.GoldenChestplate, Count: 1}) })
	check("chestplate by command", names, up, packet.SoundEventEquipGold, 0.9)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, ItemStack{Name: itemname.GoldenChestplate, Count: 1}) })
	check("the same again", names, up, "", 0)
	names, up = heard(feet[1], func() { p.Armour().SetItem(1, ItemStack{}) })
	check("taken off", names, up, "", 0)

	var base float32
	onRegion(d, func(*world.Region) { base = o.entity.Position()[1] })
	names, up = heard(base, func() { o.SetSlot(o.m, mob.EquipHead, behavior.Item{Name: itemname.GoldenHelmet, Count: 1}) })
	check("mob's helmet", names, up, packet.SoundEventEquipGold, 1.67875)
	names, up = heard(base, func() { o.wearItem(mob.EquipFeet, ItemStack{Name: itemname.IronBoots, Count: 1}) })
	check("mob's boots", names, up, packet.SoundEventEquipIron, 0)
	names, up = heard(base, func() { o.wearItem(mob.EquipHead, ItemStack{Name: "minecraft:stone", Count: 1}) })
	check("stone on the head", names, up, "", 0)
}
