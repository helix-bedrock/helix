package item_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/internal/regtest"
	"github.com/helix-bedrock/world/nbtkey"
)

// nbtStringMax is the longest string NBT holds.
const nbtStringMax = 1<<15 - 1

// loreOf is a tag with lore lines of letters, about size bytes in all.
func loreOf(size int) map[string]any {
	var lines []any
	for left := size; left > 0; left -= nbtStringMax {
		lines = append(lines, strings.Repeat("a", min(left, nbtStringMax)))
	}
	return map[string]any{nbtkey.Display: map[string]any{nbtkey.Lore: lines}}
}

// TestOversizedItemSentWithoutData sends an item whose data is over the limit: every way a
// client gets it (its own slots, another's view, a block entity) is the same item without the
// data, and the server's stack keeps all of it.
func TestOversizedItemSentWithoutData(t *testing.T) {
	reg := regtest.Vanilla(t)
	big := item.Stack{Name: itemname.Stick, Count: 3, NetID: 7, Tag: loreOf(item.ClientDataLimit + 1)}
	if big.Fits() {
		t.Fatal("an item over the limit fits")
	}
	for own, got := range map[bool]item.Stack{true: big, false: big} {
		n := got.NetworkAs(reg, own)
		if n.Stack.NBTData != nil || n.Stack.CanBePlacedOn != nil || n.Stack.CanBreak != nil {
			t.Errorf("own %v: sent with its data (%d keys)", own, len(n.Stack.NBTData))
		}
		if n.StackNetworkID != big.NetID || n.Stack.Count != uint16(big.Count) || n.Stack.NetworkID == 0 {
			t.Errorf("own %v: stand-in is not the same item: %+v", own, n)
		}
	}
	for name, m := range map[string]map[string]any{"shown": big.ShownNBT(), "whole": big.ClientNBT()} {
		if _, ok := m[nbtkey.Tag]; ok {
			t.Errorf("%s block entity form keeps its data", name)
		}
		if m[nbtkey.Name] != big.Name || m[nbtkey.Count] != big.Count {
			t.Errorf("%s block entity form is not the same item: %v", name, m)
		}
	}
	if len(loreLines(big)) == 0 {
		t.Fatal("the server's stack lost its data")
	}
}

// loreLines is the lore of s.
func loreLines(s item.Stack) []any {
	d, _ := s.Tag[nbtkey.Display].(map[string]any)
	l, _ := d[nbtkey.Lore].([]any)
	return l
}

// TestItemsUnderLimitSentWhole checks that items within the limit go as before: one just under
// it, and a shulker box full of named items.
func TestItemsUnderLimitSentWhole(t *testing.T) {
	reg := regtest.Vanilla(t)
	// The lore's NBT headers take some bytes of the limit.
	const headroom = 1 << 10
	near := item.Stack{Name: itemname.Stick, Count: 1, Tag: loreOf(item.ClientDataLimit - headroom)}
	if !near.Fits() || near.Network(reg).Stack.NBTData == nil || near.ShownNBT()[nbtkey.Tag] == nil {
		t.Fatal("an item under the limit was sent without its data")
	}
	const boxSlots = 27 // a shulker box's slots
	items := make([]any, 0, boxSlots)
	for i := range boxSlots {
		named := item.Stack{Name: itemname.Diamond, Count: 64, Tag: map[string]any{nbtkey.Display: map[string]any{nbtkey.Name: fmt.Sprintf("diamond %d", i)}}}
		items = append(items, named.NBT(i, true))
	}
	box := item.Stack{Name: blockname.UndyedShulkerBox, Count: 1, Tag: map[string]any{nbtkey.Items: items}}
	for _, own := range []bool{true, false} {
		got, _ := box.NetworkAs(reg, own).Stack.NBTData[nbtkey.Items].([]any)
		if len(got) != len(items) {
			t.Errorf("own %v: shulker box sent with %d of its %d items", own, len(got), len(items))
		}
	}
}
