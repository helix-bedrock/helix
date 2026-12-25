package horse_test

import (
	"reflect"
	"testing"

	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"

	"github.com/helix-bedrock/helix/actor/mob/horse"
	"github.com/helix-bedrock/helix/game/item"
)

// carpet is a llama's only equip slot, whose number is not its place.
var carpet = []state.EquipSlot{{Slot: 1, Item: blockname.WhiteCarpet, AcceptedItems: []string{blockname.WhiteCarpet, blockname.RedCarpet}}}

// TestChestSlots checks a donkey's chest is what its inventory leaves and a llama's goes by strength.
func TestChestSlots(t *testing.T) {
	for _, c := range []struct {
		name  string
		chest horse.Chest
		equip int
		want  int
	}{
		{"donkey", horse.Chest{Size: 16}, 1, 15},
		{"llama of strength 5", horse.Chest{Size: 16, Strength: 5, PerStrength: 3}, 1, 15},
		{"llama of strength 1", horse.Chest{Size: 16, Strength: 1, PerStrength: 3}, 1, 3},
		{"more equip slots than size", horse.Chest{Size: 1}, 2, 0},
	} {
		if got := c.chest.Slots(c.equip); got != c.want {
			t.Errorf("%s: %d slots, want %d", c.name, got, c.want)
		}
	}
}

// TestSlot checks an equip slot goes by its number, a chest slot by its place, and any other is none.
func TestSlot(t *testing.T) {
	for _, c := range []struct {
		container, slot byte
		want            int
		ok              bool
	}{
		{protocol.ContainerHorseEquip, 1, 0, true},
		{protocol.ContainerHorseEquip, 0, 0, false},
		{protocol.ContainerLevelEntity, 1, 1, true},
		{protocol.ContainerLevelEntity, 0, 0, false},
		{protocol.ContainerInventory, 1, 0, false},
	} {
		if got, ok := horse.Slot(carpet, c.container, c.slot); got != c.want || ok != c.ok {
			t.Errorf("container %d slot %d is %d (%v), want %d (%v)", c.container, c.slot, got, ok, c.want, c.ok)
		}
	}
}

// TestEquipment checks the compound names the slot, what it shows and what it takes.
func TestEquipment(t *testing.T) {
	tag := func(name string) map[string]any {
		return map[string]any{nbtkey.Name: "full:" + name, "Aux": item.AnyAux}
	}
	want := map[string]any{"slots": []any{map[string]any{
		"slotNumber": int32(1),
		"item":       tag(blockname.WhiteCarpet),
		"acceptedItems": []any{
			map[string]any{"slotItem": tag(blockname.WhiteCarpet)},
			map[string]any{"slotItem": tag(blockname.RedCarpet)},
		},
	}}}
	if got := horse.Equipment(carpet, func(d string) string { return "full:" + d }); !reflect.DeepEqual(got, want) {
		t.Errorf("equipment is\n%v, want\n%v", got, want)
	}
}
