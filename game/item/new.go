package item

import (
	"maps"
	"sync"

	"github.com/helix-bedrock/helix-data/data"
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
// the item's own tag, such as Flight 1 on a rocket. Every item made by name goes through it.
func New(name string, count uint8, meta int16) Stack {
	s := Stack{Name: name, Count: count, Meta: meta}
	if tag, ok := ownTags().Made[name]; ok {
		s.Tag = CloneTag(tag)
	}
	return s
}

// addLoadedTag gives an item just read the parts of its own tag it lacks, for the items BDS
// fixes up on load (a banner's Type). Other items keep what they were saved with: an old
// rocket with no tag stays one, apart from new rockets.
func (s *Stack) addLoadedTag() {
	t := ownTags()
	tag, ok := t.Made[s.Name]
	if !ok || !loadedWithTag(t, s.Name) {
		return
	}
	out := maps.Clone(s.Tag)
	if out == nil {
		out = make(map[string]any, len(tag))
	}
	for k, v := range tag {
		if _, has := out[k]; !has {
			out[k] = CloneTag(map[string]any{k: v})[k]
		}
	}
	s.Tag = out
}

// loadedWithTag reports whether BDS gives the item its own tag when it is loaded.
func loadedWithTag(t *data.ItemTags, name string) bool {
	for _, n := range t.Loaded {
		if n == name {
			return true
		}
	}
	return false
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
