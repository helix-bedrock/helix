// Package enchant is what BDS 1.26.60 works out about enchantments: which go together on an item,
// what an enchanting table offers and draws, how many bookshelves reach it, and what enchantments
// are worth on an anvil. It knows no player and no world: what an enchantment does in a fight or to
// a block is on actor/player's Enchantment.
//
// API: advanced (may change with Minecraft versions).
package enchant

import (
	"slices"

	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/game/item"
)

const (
	// Activations is how many lists an item keeps its enchantments in.
	Activations = 3
	// AllSlots is the slot of an item a draw gives any enchantment.
	AllSlots = 0xFFFFFFFF
)

// The frequencies an enchantment can have, with what each is worth to a table's draw and on an anvil.
const (
	freqVeryRare = 1
	freqRare     = 3
	freqUncommon = 10
	freqCommon   = 30
)

// Kind is an enchantment as these rules read it.
type Kind struct {
	// ID is the ID saved in an item's "ench" list.
	ID int16
	// Frequency is how often it comes up: BDS's are 1, 3, 10 and 30.
	Frequency int32
	// Slots and SecondarySlots are the item kinds it goes on, as bits.
	Slots, SecondarySlots uint32
	// Group is the set it excludes itself from; 0 is none.
	Group int32
	// Activation is which of an item's lists it is kept in.
	Activation uint8
	// MinLevel and MaxLevel bound a level from a table.
	MinLevel, MaxLevel int32
	// MinCost is the enchanting power a level takes. Nil keeps it out of every draw.
	MinCost func(level int32) int32
	// Treasure keeps it off tables unless asked for; Discoverable false always does.
	Treasure, Discoverable bool
	// Disabled takes it out of every draw.
	Disabled bool
	// Curse stays on through a grindstone and pays nothing back.
	Curse bool
}

// goesOn reports whether the enchantment goes on an item of slot.
func (k *Kind) goesOn(slot uint32) bool { return slot&k.Slots != 0 || slot&k.SecondarySlots != 0 }

// Known is the enchantments a server has.
type Known interface {
	// Kind is the enchantment with id, false for one that is not registered.
	Kind(id int16) (Kind, bool)
	// Kinds are all of them, in ID order.
	Kinds() []Kind
	// Fits reports whether the registered enchantment with id may share an item with other, which is
	// of group.
	Fits(id, other int16, group int32) bool
}

// Book is a server's enchantments with what enchanting reads about its items and blocks.
type Book struct {
	// Known is the enchantments.
	Known Known
	// Rules is what enchanting reads about items and blocks.
	Rules *Rules
}

// List is an item's enchantments as BDS works on them.
type List struct {
	// Slot is the item's enchant slot.
	Slot uint32
	// Lists are the enchantments of each activation.
	Lists [Activations][]item.Enchant
}

// activation is the list an enchantment is kept in. One nothing knows goes in the last, so it is
// written back with the rest.
func (b Book) activation(id int16) uint8 {
	if k, ok := b.Known.Kind(id); ok && k.Activation < Activations {
		return k.Activation
	}
	return Activations - 1
}

// group is the group of an enchantment, 0 for one nothing knows.
func (b Book) group(id int16) int32 {
	k, _ := b.Known.Kind(id)
	return k.Group
}

// List reads the enchantments on s.
func (b Book) List(s item.Stack) List {
	l := List{Slot: b.Rules.Item(s.Name).Slot}
	s.EachEnchant(func(id, level int16) {
		a := b.activation(id)
		l.Lists[a] = append(l.Lists[a], item.Enchant{ID: id, Level: level})
	})
	return l
}

// addStatus is what adding an enchantment to a list did.
type addStatus uint8

const (
	// addRefused is an enchantment nothing knows, or one that does not go on the item.
	addRefused addStatus = iota
	// addAtMax is one the list has at its maximum, or that does not fit with those on it.
	addAtMax
	// addRaised is one the list has, at a higher level now.
	addRaised
	// addNew is one the list did not have.
	addNew
)

// canAdd is BDS's check of an enchantment against a list: the item's slots, then the list up to the
// same enchantment, which is raised to the higher level (one above when equal) unless at its maximum.
// Only the same activation's list is compared. index is where a raised one is, next its level.
func (b Book) canAdd(l *List, v item.Enchant) (status addStatus, index int, next int16) {
	k, ok := b.Known.Kind(v.ID)
	if !ok || !k.goesOn(l.Slot) {
		return addRefused, 0, 0
	}
	for i, have := range l.Lists[k.Activation%Activations] {
		if have.ID == v.ID {
			if int32(have.Level) >= k.MaxLevel {
				return addAtMax, 0, 0
			}
			if have.Level == v.Level {
				return addRaised, i, have.Level + 1
			}
			return addRaised, i, max(have.Level, v.Level)
		}
		if !b.Known.Fits(v.ID, have.ID, b.group(have.ID)) {
			return addAtMax, 0, 0
		}
	}
	return addNew, 0, v.Level
}

// Add puts an enchantment on a list if BDS's rules allow, and reports whether it did.
func (b Book) Add(l *List, v item.Enchant) bool {
	status, i, level := b.canAdd(l, v)
	a := b.activation(v.ID)
	switch status {
	case addNew:
		l.Lists[a] = append(l.Lists[a], item.Enchant{ID: v.ID, Level: level})
	case addRaised:
		l.Lists[a][i].Level = level
	default:
		return false
	}
	return true
}

// Apply is BDS's adding of a list to an item: what fits goes on, and a book with anything on it
// becomes an enchanted book.
func (b Book) Apply(s item.Stack, from List) item.Stack {
	l, added := b.List(s), false
	for _, list := range from.Lists {
		for _, v := range list {
			added = b.Add(&l, v) || added
		}
	}
	if !added {
		return s
	}
	if s.Name == itemname.Book {
		s.Name = itemname.EnchantedBook
	}
	return s.WithEnchants(l.Lists[:]...)
}

// OnlyCurses leaves an item with the curses of inputs, added by the usual rule. It says how many
// curses the inputs had.
func (b Book) OnlyCurses(s item.Stack, inputs ...item.Stack) (cursed item.Stack, curses int) {
	l := List{Slot: b.Rules.Item(s.Name).Slot}
	for _, in := range inputs {
		in.EachEnchant(func(id, level int16) {
			if k, ok := b.Known.Kind(id); ok && k.Curse {
				b.Add(&l, item.Enchant{ID: id, Level: level})
				curses++
			}
		})
	}
	return s.WithEnchants(l.Lists[:]...), curses
}

// AddCurses puts the curses of inputs on s, each enchantment and level once, by the usual rule.
func (b Book) AddCurses(s item.Stack, inputs ...item.Stack) item.Stack {
	var curses []item.Enchant
	for _, in := range inputs {
		in.EachEnchant(func(id, level int16) {
			v := item.Enchant{ID: id, Level: level}
			if k, ok := b.Known.Kind(id); ok && k.Curse && !slices.Contains(curses, v) {
				curses = append(curses, v)
			}
		})
	}
	if len(curses) == 0 {
		return s
	}
	l, added := b.List(s), false
	for _, v := range curses {
		added = b.Add(&l, v) || added
	}
	if added {
		s = s.WithEnchants(l.Lists[:]...)
	}
	return s
}

// Weight is what an item's enchantments are worth on an anvil, by their frequency: a book's cost
// half what an item's do.
func (b Book) Weight(s item.Stack, book bool) int32 {
	var sum int32
	s.EachEnchant(func(id, level int16) {
		if k, ok := b.Known.Kind(id); ok {
			sum += int32(level) * anvilWeight(k.Frequency, book)
		}
	})
	return sum
}

// anvilWeight is what a level of an enchantment of that frequency is worth on an anvil.
func anvilWeight(frequency int32, book bool) int32 {
	switch {
	case book && frequency == freqVeryRare:
		return 4
	case book && frequency == freqRare:
		return 2
	case book:
		return 1
	case frequency == freqVeryRare:
		return 8
	case frequency == freqRare:
		return 4
	case frequency == freqUncommon:
		return 2
	case frequency == freqCommon:
		return 1
	}
	return 0
}

// Refund is what a grindstone pays for s: each enchantment's minimum cost at its level, curses
// paying nothing.
func (b Book) Refund(s item.Stack) int32 {
	var sum int32
	s.EachEnchant(func(id, level int16) {
		if k, ok := b.Known.Kind(id); ok && !k.Curse && k.MinCost != nil {
			sum += k.MinCost(int32(level))
		}
	})
	return sum
}
