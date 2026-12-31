package item

import (
	"maps"
	"reflect"
	"slices"

	"github.com/helix-bedrock/helix-data/blockname"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/server/registry"
	"github.com/helix-bedrock/world/nbtkey"
)

// Stack is a stack of items the server holds. The client only ever
// sees copies; what it says it holds is never read back.
type Stack struct {
	// Name is the item's name, such as "minecraft:stick"; empty for no item.
	Name string
	// Meta is the item's aux value (BDS's "Damage").
	Meta int16
	// Count is how many items are in the stack.
	Count uint8
	// Block is a block item's block, as BDS saves it ({name, states,
	// version}); nil for other items.
	Block map[string]any
	// Tag is the item's user data (BDS's "tag").
	Tag map[string]any

	// saved keeps the other fields of the saved item (CanPlaceOn,
	// CanDestroy, WasPickedUp, ...), written back as they were.
	saved map[string]any
	// netID is the stack's network ID, which the client names it by.
	NetID int32
	// stored is what a storage item (a bundle) holds, one entry a slot. It is never
	// changed in place: a change makes a new slice, so copies of the stack (a request's
	// work copy) keep what they had.
	Holds []Stack
	// StoredWeight is what stored weighs, saved as BDS's "bundle_weight".
	HoldsWeight int32
	// storageID is the item's dynamic container ID plus one (BDS's runtime "bundle_id"
	// tag); 0 until the server gives it one.
	StorageID int32
}

// Empty reports whether the slot holds nothing.
func (s Stack) Empty() bool { return s.Count == 0 || s.Name == "" }

// StacksWith reports whether o can join s in one slot, as BDS matches
// stacks: same item, aux value, block, data and blocks it may be placed on and break in adventure.
// What a storage item holds does not count: compare it with HoldsSame where it matters.
func (s Stack) StacksWith(o Stack) bool {
	return s.Name == o.Name && s.Meta == o.Meta && sameBlock(s.Block, o.Block) && TagsEqual(s.Tag, o.Tag) &&
		slices.Equal(s.CanPlaceOn(), o.CanPlaceOn()) && slices.Equal(s.CanDestroy(), o.CanDestroy())
}

// Recounts reports whether s is what was in the slot before with nothing but its count changed.
// Clients know such a stack by the ID it had, as in BDS: what they ask for while a hopper takes
// from it or adds to it still names it.
func (s Stack) Recounts(was Stack) bool {
	return was.NetID != 0 && !s.Empty() && !was.Empty() && s.StorageID == was.StorageID && s.StacksWith(was)
}

// HoldsSame reports whether two storage items hold the same in the same slots, whatever the
// IDs of what they hold. Items that hold nothing hold the same.
func (s Stack) HoldsSame(o Stack) bool {
	for i := range max(len(s.Holds), len(o.Holds)) {
		var a, b Stack
		if i < len(s.Holds) {
			a = s.Holds[i]
		}
		if i < len(o.Holds) {
			b = o.Holds[i]
		}
		if !a.Same(b) {
			return false
		}
	}
	return true
}

// Same reports whether two stacks are the same items holding the same, whatever their IDs.
func (a Stack) Same(b Stack) bool {
	if a.Empty() || b.Empty() {
		return a.Empty() && b.Empty()
	}
	return a.Count == b.Count && a.StacksWith(b) && a.HoldsSame(b)
}

// Unchanged reports whether two states of a slot are the same stack, unchanged, what a
// storage item holds included: filling a bundle changes neither its ID nor its count.
// Contents are never changed in place, so the same slice is the same contents.
func (a Stack) Unchanged(b Stack) bool {
	if a.NetID != b.NetID || a.Count != b.Count || len(a.Holds) != len(b.Holds) {
		return false
	}
	return len(a.Holds) == 0 || &a.Holds[0] == &b.Holds[0]
}

// sameBlock reports whether two saved blocks are the same block in the same state. The
// version they were saved by does not count: an item from an older or a BDS world is the
// same as one made today.
func sameBlock(a, b map[string]any) bool {
	return (a == nil) == (b == nil) && a[nbtkey.BlockName] == b[nbtkey.BlockName] &&
		reflect.DeepEqual(a[nbtkey.States], b[nbtkey.States])
}

// TagsEqual reports whether two tags are the same. Big contents (contents.go) are the same
// only as the same holder, which is changed from another goroutine and never compared deeply.
func TagsEqual(a, b map[string]any) bool {
	ha, hb := ContentsIn(a), ContentsIn(b)
	pa, pb := PagesIn(a), PagesIn(b)
	if ha == nil && hb == nil && pa == nil && pb == nil {
		return reflect.DeepEqual(a, b)
	}
	if !sameContents(ha, hb) || !sameContents(pa, pb) || len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if k == nbtkey.Items && ha != nil || k == nbtkey.Pages && pa != nil {
			continue
		}
		if w, ok := b[k]; !ok || !reflect.DeepEqual(v, w) {
			return false
		}
	}
	return true
}

// MaxStack returns how many of the stack's item fit in one slot.
func (s Stack) MaxStack(reg *registry.Registry) uint8 {
	if t, ok := reg.Items.ByName(s.Name); ok {
		return t.MaxStack
	}
	return 0
}

// Bare returns the stack without a network ID and without the saved fields Helix does not
// use, as an item made anew.
func (s Stack) Bare() Stack {
	s.NetID, s.saved = 0, nil
	return s
}

// WithTag sets one tag of s, on a Tag of its own. A nil value removes it.
func (s Stack) WithTag(key string, value any) Stack {
	tag := maps.Clone(s.Tag)
	if tag == nil {
		tag = map[string]any{}
	}
	if value == nil {
		delete(tag, key)
	} else {
		tag[key] = value
	}
	// An empty tag is no tag, so the item still stacks with untagged ones.
	if len(tag) == 0 {
		tag = nil
	}
	s.Tag = tag
	return s
}

// Damage is the damage an item has taken, 0 when new (BDS's int tag "Damage").
func (s Stack) Damage() int32 {
	d, _ := s.Tag[nbtkey.Damage].(int32)
	return d
}

// Data returns the item's data value as commands see it: the damage of a tool, another item's aux value.
func (s Stack) Data() int32 {
	if d := s.Damage(); d != 0 {
		return d
	}
	return int32(s.Meta)
}

// WithDamage is s with its damage set.
func (s Stack) WithDamage(damage int32) Stack { return s.WithTag(nbtkey.Damage, damage) }

// Damageable reports whether s wears out: it has durability, maxDamage of it, and is not marked
// unbreakable.
func (s Stack) Damageable(maxDamage int32) bool {
	if s.Empty() || maxDamage <= 0 {
		return false
	}
	u, _ := s.Tag[nbtkey.Unbreakable].(uint8)
	return u == 0
}

// RepairCost returns what anvils have added to the item's price.
func (s Stack) RepairCost() int32 {
	v, _ := s.Tag[nbtkey.RepairCost].(int32)
	return v
}

// WithRepairCost returns the item with that price.
func (s Stack) WithRepairCost(cost int32) Stack { return s.WithTag(nbtkey.RepairCost, cost) }

// CustomName returns the stack's custom name (display Name), "" for none.
func (s Stack) CustomName() string {
	display, _ := s.Tag[nbtkey.Display].(map[string]any)
	name, _ := display[nbtkey.Name].(string)
	return name
}

// WithName returns the stack with a custom name, or none for "". It copies the data.
func (s Stack) WithName(name string) Stack {
	if name == "" {
		return s.withDisplay(nbtkey.Name, nil)
	}
	return s.withDisplay(nbtkey.Name, name)
}

// Lore returns the stack's lore lines.
func (s Stack) Lore() []string {
	display, _ := s.Tag[nbtkey.Display].(map[string]any)
	l, _ := display[nbtkey.Lore].([]any)
	out := make([]string, 0, len(l))
	for _, v := range l {
		if line, ok := v.(string); ok {
			out = append(out, line)
		}
	}
	return out
}

// WithLore returns the stack with its lore set to lines, the rest of its data kept. It
// copies the data, so the stack it was made from is unchanged.
func (s Stack) WithLore(lines ...string) Stack {
	return s.withDisplay(nbtkey.Lore, lines)
}

// withDisplay sets one field of the item's display compound, nil to remove it.
func (s Stack) withDisplay(key string, value any) Stack {
	display, _ := s.Tag[nbtkey.Display].(map[string]any)
	next := make(map[string]any, len(display)+1)
	for k, v := range display {
		next[k] = v
	}
	if lines, ok := value.([]string); ok {
		l := make([]any, len(lines))
		for i, line := range lines {
			l[i] = line
		}
		value = l
	}
	if value == nil {
		delete(next, key)
	} else {
		next[key] = value
	}
	if len(next) == 0 {
		return s.WithTag(nbtkey.Display, nil)
	}
	return s.WithTag(nbtkey.Display, next)
}

// IsMap reports whether the item is a map drawn on, not an empty one.
func (s Stack) IsMap() bool { return s.Name == itemname.FilledMap }

// PlantedBlocks is the block of each item named differently from what it places.
// Signs are not here: their block depends on the face clicked and their block
// entities are not built. Banners place in item_banner.go.
var PlantedBlocks = map[string]string{
	itemname.Redstone:         blockname.RedstoneWire,
	itemname.Repeater:         blockname.UnpoweredRepeater,
	itemname.Comparator:       blockname.UnpoweredComparator,
	itemname.String:           blockname.TripWire,
	itemname.SugarCane:        blockname.Reeds,
	itemname.WheatSeeds:       blockname.Wheat,
	itemname.BeetrootSeeds:    blockname.Beetroot,
	itemname.Carrot:           blockname.Carrots,
	itemname.Potato:           blockname.Potatoes,
	itemname.MelonSeeds:       blockname.MelonStem,
	itemname.PumpkinSeeds:     blockname.PumpkinStem,
	itemname.TorchflowerSeeds: blockname.TorchflowerCrop,
	itemname.PitcherPod:       blockname.PitcherCrop,
	itemname.SweetBerries:     blockname.SweetBerryBush,
	itemname.GlowBerries:      blockname.CaveVines,
	itemname.CocoaBeans:       blockname.Cocoa,
}

// Planter is the item that plants a block, "" for a block with an item of its own name.
func Planter(block string) string {
	for planter, placed := range PlantedBlocks {
		if placed == block {
			return planter
		}
	}
	return ""
}

// The tag an armour trim is saved in on the item, and its two fields.
const (
	// TrimTag is the compound of the trim; an item without it has none.
	TrimTag = "Trim"
	// TrimMaterial is the ID of the trim's material in it.
	TrimMaterial = "Material"
	// TrimPattern is the ID of the trim's pattern in it.
	TrimPattern = "Pattern"
)
