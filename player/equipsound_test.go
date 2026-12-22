package player

import (
	"testing"

	"github.com/helix-bedrock/protocol/packet"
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
