package enchant

import (
	"strings"

	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/world/nbtkey"
	"github.com/helix-bedrock/worldgen/rand"
)

// BDS 1.26.60's enchanting table.
const (
	// OptionCount is how many options a table offers.
	OptionCount = 3
	// MaxShelves is the most bookshelves that count.
	MaxShelves = 15
	// wordKinds and wordsMin make an option's name 3 or 4 words.
	wordKinds = 2
	wordsMin  = 3
	// drawSpread and drawSpreadBase are the spread of a draw's power, drawMoreSpan how the chance of
	// more enchantments falls.
	drawSpread     = 0.3
	drawSpreadBase = 0.15
	drawMoreSpan   = 50
)

// Option is one of the choices of an enchanting table.
type Option struct {
	// Cost is the level the player must have. The level paid is the option's place, 1 to 3.
	Cost int32
	// Slot is the item's enchant slot.
	Slot uint32
	// Enchants are what it adds, in the three activation lists.
	Enchants [Activations][]item.Enchant
	// Name is the words the client shows in the table's script.
	Name string
	// NetworkID is what the client names the option by.
	NetworkID uint32
}

// Network is the option as the packet carries it.
func (o Option) Network() protocol.EnchantmentOption {
	out := protocol.EnchantmentOption{
		Cost: uint8(max(min(o.Cost, 255), 0)), Name: o.Name, RecipeNetworkID: o.NetworkID, //nolint:gosec // clamped
		Enchantments: protocol.ItemEnchantments{Slot: int32(o.Slot)}, //nolint:gosec // BDS keeps it as the same bits
	}
	for i, list := range o.Enchants {
		for _, v := range list {
			out.Enchantments.Enchantments[i] = append(out.Enchantments.Enchantments[i], protocol.EnchantmentInstance{Type: byte(v.ID), Level: byte(v.Level)}) //nolint:gosec // the wire holds a byte
		}
	}
	return out
}

// Costs is BDS's sum of a table's three costs; limit is the most shelves that count.
func Costs(m *rand.MT, shelves, limit int32) [OptionCount]int32 {
	b := min(shelves, limit)
	base := m.IntN(8) + b>>1
	base += m.IntN(b + 1)
	return [OptionCount]int32{max((base+1)/3, 1), (2*base+2)/3 + 1, max(base+1, 2*b)}
}

// Takes reports whether a table has options for s: nothing for an item already enchanted or one that
// takes none.
func (b Book) Takes(s item.Stack) bool {
	return !s.Empty() && s.Tag[nbtkey.Ench] == nil && b.Rules.Item(s.Name).Value > 0
}

// Options is BDS's options for the item called name: three costs and a draw for each, all from one
// Random with seed, so the same item shows the same options until the player enchants. shelves is how
// many power the table, limit the most that count, and id numbers an option.
func (b Book) Options(seed uint32, name string, shelves, limit int32, id func() uint32) []Option {
	m := rand.NewMT(seed)
	costs := Costs(m, shelves, limit)
	opts := make([]Option, 0, OptionCount)
	for _, cost := range costs {
		l := b.Draw(m, name, cost, 0, false)
		opts = append(opts, Option{Cost: cost, Slot: l.Slot, Enchants: l.Lists, Name: b.Rules.optionName(m), NetworkID: id()})
	}
	return opts
}

// optionName draws the words an option is shown by.
func (r *Rules) optionName(m *rand.MT) string {
	var name strings.Builder
	for range m.IntN(wordKinds) + wordsMin {
		name.WriteString(r.words[m.IntN(int32(len(r.words)))]) //nolint:gosec // a short list
	}
	return name.String()
}

// pool is what a draw can still pick from.
type pool struct {
	// entries are the enchantments, total the sum of their weights.
	entries []poolEntry
	total   int32
}

// poolEntry is an enchantment in a pool, with its weight.
type poolEntry struct {
	v      item.Enchant
	weight int32
}

// Draw is BDS's draw for the item called name: its enchant value and the cost set a power; every
// enchantment the item takes goes in the pool at the highest level that power reaches; one is picked
// by weight, then more while chance allows, each only if it fits with those picked. BDS never reads
// the maximum cost here. treasure lets treasure enchantments in.
func (b Book) Draw(m *rand.MT, name string, cost, bonus int32, treasure bool) List {
	it := b.Rules.Item(name)
	l := List{Slot: it.Slot}
	if it.Slot == 0 || bonus+it.Value <= 0 {
		return l
	}
	span := (bonus+it.Value)>>2 + 1
	first := m.IntN(span)
	second := m.IntN(span)
	spread := m.Float()*drawSpread - drawSpreadBase + 1
	power := max(int32(spread*float32(first+cost+second+1)+0.5), 1)
	p := b.pool(it.Slot, power, treasure)
	n := len(p.entries)
	if n == 0 {
		return l
	}
	b.Add(&l, p.pick(m))
	for i := 1; m.IntN(drawMoreSpan) <= power && i < n; i++ {
		b.Add(&l, p.pick(m))
		power = 4*power/5 + 1
	}
	return l
}

// pool is what a draw can pick from at power.
func (b Book) pool(slot uint32, power int32, treasure bool) pool {
	var p pool
	for _, k := range b.Known.Kinds() {
		if k.Disabled || slot != AllSlots && !k.goesOn(slot) || k.Treasure && !treasure || !k.Discoverable || k.MinCost == nil {
			continue
		}
		at := k.MinLevel - 1
		for at < k.MaxLevel && power >= k.MinCost(at+1) {
			at++
		}
		if at >= k.MinLevel {
			p.entries = append(p.entries, poolEntry{v: item.Enchant{ID: k.ID, Level: int16(at)}, weight: drawWeight(k.Frequency)}) //nolint:gosec // levels are small
			p.total += drawWeight(k.Frequency)
		}
	}
	return p
}

// drawWeight is what a frequency is worth in a draw.
func drawWeight(frequency int32) int32 {
	switch frequency {
	case freqVeryRare:
		return 1
	case freqRare:
		return 2
	case freqUncommon:
		return 5
	case freqCommon:
		return 10
	}
	return 0
}

// pick takes one entry out of the pool by weight. With nothing left to weigh it is the first, which
// stays in the pool. The pool has an entry.
func (p *pool) pick(m *rand.MT) item.Enchant {
	left := m.IntN(p.total)
	for i, e := range p.entries {
		if left -= e.weight; left < 0 {
			p.entries = append(p.entries[:i], p.entries[i+1:]...)
			p.total -= e.weight
			return e.v
		}
	}
	return p.entries[0].v
}
