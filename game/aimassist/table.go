// Package aimassist works out what aim assist prefers to aim at: how much each kind of mob counts
// under each preset and item category, as numbers clients look up.
//
// API: advanced. It follows the game's own data and rules.
package aimassist

import (
	"cmp"
	"maps"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// What a target counts for when no category says so.
const (
	// plainPriority is a target's in a category without a default of its own.
	plainPriority = 1
	// excludedPriority is a target's that the preset leaves out: clients never aim at it.
	excludedPriority = -2
)

// UpdateTicks is how many ticks lie between two looks at each target.
const UpdateTicks = 21

// Index is a number clients know a preset, category or kind of target by, plus one: the zero Index
// is none.
type Index int32

// Data is the index as actor data has it, -1 for none.
func (i Index) Data() int32 { return int32(i) - 1 }

// entry is what one priority is for.
type entry struct {
	// preset, category and target are as clients know them. Category 0 is the one of targets
	// the preset leaves out.
	preset, category, target int32
}

// compare orders entries as the packet has them.
func (e entry) compare(o entry) int {
	return cmp.Or(cmp.Compare(e.preset, o.preset), cmp.Compare(e.category, o.category), cmp.Compare(e.target, o.target))
}

// Table holds the priorities of a server. They are worked out for the presets players use now and
// kept until the server ends; an index never changes. Safe from any goroutine.
type Table struct {
	// known are the presets and categories there are.
	known *packet.CameraAimAssistPresets
	// active is set while a player uses a preset.
	active atomic.Bool
	// mu guards the fields below.
	mu sync.Mutex
	// using counts the players of each preset in use.
	using map[string]int
	// presets, categories and targets are the indices given out by name.
	presets, categories, targets map[string]int32
	// priorities is the table itself.
	priorities map[entry]int32
	// changed is set when clients have not been sent the table as it is.
	changed bool
}

// NewTable returns the empty table of the presets and categories of known.
func NewTable(known *packet.CameraAimAssistPresets) *Table {
	return &Table{
		known: known, using: map[string]int{}, presets: map[string]int32{}, categories: map[string]int32{},
		targets: map[string]int32{}, priorities: map[entry]int32{},
	}
}

// Active reports whether a player uses a preset, so targets need to be looked at.
func (t *Table) Active() bool { return t.active.Load() }

// Join counts one more player of a preset; Leave ends it.
func (t *Table) Join(preset string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.using[preset]++
	t.active.Store(true)
}

// Leave counts one player of a preset less. Its priorities stay.
func (t *Table) Leave(preset string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.using[preset]--; t.using[preset] <= 0 {
		delete(t.using, preset)
	}
	t.active.Store(len(t.using) > 0)
}

// Held is the preset's index and that of the category a player with item in hand aims by, "" for an
// empty hand; none for a preset or category there is not.
func (t *Table) Held(preset, item string) (Index, Index) {
	i := slices.IndexFunc(t.known.Presets, func(p protocol.CameraAimAssistPreset) bool { return p.Identifier == preset })
	if i < 0 {
		return 0, 0
	}
	category, ok := categoryOf(&t.known.Presets[i], item)
	t.mu.Lock()
	defer t.mu.Unlock()
	at := Index(t.presetIndex(preset) + 1)
	if !ok {
		return at, 0
	}
	return at, Index(t.categoryIndex(category) + 1)
}

// categoryOf is the category of an item under a preset.
func categoryOf(p *protocol.CameraAimAssistPreset, item string) (string, bool) {
	if item == "" {
		return p.HandSettings.Value()
	}
	for _, s := range p.ItemSettings {
		if s.Item == item {
			return s.Category, true
		}
	}
	return p.DefaultItemSettings.Value()
}

// presetIndex is the index of a preset, counted from 0 in the order they are met. Under mu.
func (t *Table) presetIndex(name string) int32 { return indexOf(t.presets, name, 0) }

// categoryIndex is the index of a category, counted from 1. Under mu.
func (t *Table) categoryIndex(name string) int32 { return indexOf(t.categories, name, 1) }

// indexOf is the index of name in all, given the next one from first on when it has none.
func indexOf(all map[string]int32, name string, first int32) int32 {
	i, ok := all[name]
	if !ok {
		i = first + int32(len(all)) //nolint:gosec // a few names
		all[name] = i
	}
	return i
}

// Target looks at a target of a kind and its type families, sets what it counts for under each
// preset in use, and returns the index of its kind.
func (t *Table) Target(kind string, families []string) Index {
	t.mu.Lock()
	defer t.mu.Unlock()
	target := indexOf(t.targets, kind, 0)
	for i := range t.known.Presets {
		p := &t.known.Presets[i]
		if t.using[p.Identifier] == 0 {
			continue
		}
		at := entry{preset: t.presetIndex(p.Identifier), target: target}
		if excluded(p, kind, families) {
			t.set(at, excludedPriority)
			continue
		}
		// The last category is met first, as on BDS.
		for j := range slices.Backward(t.known.Categories) {
			c := &t.known.Categories[j]
			at.category = t.categoryIndex(c.Name)
			t.set(at, priority(&c.Priorities, kind, families))
		}
	}
	return Index(target + 1)
}

// set keeps a priority. Under mu.
func (t *Table) set(at entry, to int32) {
	if old, ok := t.priorities[at]; !ok || old != to {
		t.priorities[at], t.changed = to, true
	}
}

// excluded reports whether a preset leaves out targets of a kind with these families.
func excluded(p *protocol.CameraAimAssistPreset, kind string, families []string) bool {
	return slices.Contains(p.EntityExclusions, kind) ||
		slices.ContainsFunc(families, func(f string) bool { return slices.Contains(p.EntityTypeFamilyExclusions, f) })
}

// priority is what a category counts a target for: the most its kind or one of its families is
// listed with, else the category's default.
func priority(c *protocol.CameraAimAssistPriorities, kind string, families []string) int32 {
	best, listed := int32(0), false
	for _, e := range c.Entities {
		if e.Identifier == kind {
			best, listed = e.Priority, true
			break
		}
	}
	for _, e := range c.EntityTypeFamilies {
		if slices.Contains(families, e.Identifier) && (!listed || e.Priority > best) {
			best, listed = e.Priority, true
		}
	}
	if listed {
		return best
	}
	if d, ok := c.EntityDefault.Value(); ok {
		return d
	}
	return plainPriority
}

// Changes returns the whole table for every client when anything in it changed since the last call,
// nil otherwise.
func (t *Table) Changes() *packet.CameraAimAssistActorPriority {
	if !t.Active() {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.changed {
		return nil
	}
	t.changed = false
	pk := &packet.CameraAimAssistActorPriority{PriorityData: make([]protocol.CameraAimAssistActorPriorityData, 0, len(t.priorities))}
	for _, e := range slices.SortedFunc(maps.Keys(t.priorities), entry.compare) {
		pk.PriorityData = append(pk.PriorityData, protocol.CameraAimAssistActorPriorityData{
			PresetIndex: e.preset, CategoryIndex: e.category, ActorIndex: e.target, Priority: t.priorities[e],
		})
	}
	return pk
}
