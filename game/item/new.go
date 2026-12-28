package item

import (
	"maps"
	"math/rand/v2"
	"slices"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/world/nbtkey"
)

// ownTags are the tags BDS gives items of their own. A server does not start without the
// table, so a failed read leaves every item without one.
var ownTags = sync.OnceValue(func() *data.ItemTags {
	t, err := data.ReadItemTags()
	if err != nil {
		return &data.ItemTags{}
	}
	return t
})

// New is count items called name with the aux value meta, made as BDS makes a new item: with
// the item's own tag, such as Flight 1 on a rocket or a Damage of 0 on an item with durability.
// Every item made by name goes through it. The wear of a tool given as its aux value moves to
// its Damage, as WearFromAux does.
func New(name string, count uint8, meta int16) Stack {
	s := Stack{Name: name, Count: count, Meta: meta}
	s.WearFromAux()
	s.addOwnTag()
	return s
}

// ownTag is the tag BDS gives a new item of name, nil for none: its entry in the table, or a
// Damage of 0 for an item with durability.
func ownTag(name string) map[string]any {
	if tag, ok := ownTags().Made[name]; ok {
		return tag
	}
	if savedDurability()[name].MaxDamage > 0 {
		return newWear
	}
	return nil
}

// newWear is the tag of a new item with durability: no wear yet.
var newWear = map[string]any{nbtkey.Damage: int32(0)}

// addLoadedTag gives an item just read the parts of its own tag it lacks, for the items BDS
// fixes up on load: a banner's Type, the Damage of an item with durability. Other items keep
// what they were saved with: an old rocket with no tag stays one, apart from new rockets.
func (s *Stack) addLoadedTag() {
	if loadedWithTag(s.Name) {
		s.addOwnTag()
	}
}

// addOwnTag gives the item the parts of its own tag it lacks, each a copy of its own.
func (s *Stack) addOwnTag() {
	tag := ownTag(s.Name)
	if tag == nil {
		return
	}
	out := maps.Clone(s.Tag)
	if out == nil {
		out = make(map[string]any, len(tag))
	}
	for k, v := range tag {
		if _, has := out[k]; !has {
			out[k] = cloneTagValue(v)
		}
	}
	s.Tag = out
}

// loadedWithTag reports whether BDS gives the item its own tag when it is loaded: items with
// durability and those the table lists.
func loadedWithTag(name string) bool {
	return savedDurability()[name].MaxDamage > 0 || slices.Contains(ownTags().Loaded, name)
}

// CloneTag deep copies an item tag: nested compounds and lists are copied too, so a change
// does not reach other stacks.
func CloneTag(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneTagValue(v)
	}
	return out
}

// cloneTagValue deep copies one NBT value; numbers and strings are values already.
func cloneTagValue(v any) any {
	switch t := v.(type) {
	case map[string]any:
		return CloneTag(t)
	case []any:
		l := make([]any, len(t))
		for i, x := range t {
			l[i] = cloneTagValue(x)
		}
		return l
	case []map[string]any:
		l := make([]map[string]any, len(t))
		for i, x := range t {
			l[i] = CloneTag(x)
		}
		return l
	case []int32:
		return append([]int32(nil), t...)
	case []byte:
		return append([]byte(nil), t...)
	case []int64:
		return append([]int64(nil), t...)
	}
	return v
}

const (
	// scatterInset and scatterSpan are the least and the range of where in a block, on each axis, an item it drops appears.
	scatterInset, scatterSpan = 0.15, 0.7
	// scatterDrift is the range of a new item's speed to each side, in blocks a tick, half of it either way.
	scatterDrift = 0.2
	// scatterUp is a new item's speed up.
	scatterUp = 0.2
)

// ScatterSpot is where in a block an item the block drops appears, rolled from rnd.
func ScatterSpot(rnd *rand.Rand) mgl32.Vec3 {
	at := func() float32 { return rnd.Float32()*scatterSpan + scatterInset }
	return mgl32.Vec3{at(), at(), at()}
}

// ScatterSpeed is how a new item moves, rolled from rnd: a little to a side, and up.
func ScatterSpeed(rnd *rand.Rand) mgl32.Vec3 {
	side := func() float32 { return rnd.Float32()*scatterDrift - scatterDrift/2 }
	return mgl32.Vec3{side(), scatterUp, side()}
}
