package player

import (
	"math/rand/v2"
	"slices"

	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/nbtkey"
	wgrand "github.com/helix-bedrock/worldgen/rand"
)

// Generated containers (village house chests, dungeon chests, temple barrels...) keep the
// loot table worldgen gave them until they are first opened or broken, or a hopper, a comparator or their own dispenser looks into them. Then the table is
// rolled into their own slots as BDS fills a container: a Mersenne Twister seeded with the
// saved LootTableSeed (a random seed when it is 0) rolls the table, the empty slots are
// shuffled, stacks are split while there are more empty slots than stacks, the stacks are
// shuffled and each goes into the next slot from the end of the shuffled list. Stacks with
// no slot left are put onto the stacks already there (pack). The table is then forgotten.

// containerLootRandom is the seeded random a container's loot is rolled and laid out with.
type containerLootRandom struct{ mt *wgrand.MT }

func (l containerLootRandom) Intn(n int32) int32   { return l.mt.IntN(n) }
func (l containerLootRandom) Int32N(n int32) int32 { return l.mt.IntN(n) }
func (l containerLootRandom) Float() float32       { return l.mt.Float() }

// below draws an index under n for a shuffle, as BDS's shuffle does: the raw output
// modulo n.
func (l containerLootRandom) below(n int) int { return int(l.mt.Uint32() % uint32(n)) } //nolint:gosec // n is a small slot or stack count

// coin is a fair coin flip. It reads bit 27 of the raw output, as BDS's coin flip does.
func (l containerLootRandom) coin() bool { return l.mt.Uint32()&(1<<27) != 0 }

// unpackLoot rolls this half's loot table into its slots, if it still has one. opener is
// the player who opens the container, nil when something else unpacks it.
// Runs: the region that owns the chest, with its items loaded.
func (c *Chest) unpackLoot(opener *Player) {
	table, seed := takeLootTable(c.saved)
	if table == "" {
		return
	}
	c.chunk.Changed()
	c.rollLoot(table, seed, opener)
}

// takeLootTable takes the loot table and its seed out of the saved fields of a generated
// container, which rolls it only once. The table is empty when it has none left.
func takeLootTable(saved map[string]any) (table string, seed int32) {
	if table, _ = saved[nbtkey.LootTable].(string); table == "" {
		return "", 0
	}
	seed, _ = saved[nbtkey.LootTableSeed].(int32)
	delete(saved, nbtkey.LootTable)
	delete(saved, nbtkey.LootTableSeed)
	return table, seed
}

// rollLoot rolls a loot table into these slots; a seed of 0 draws a random one. opener is
// the player who opened the container, nil for none.
func (c *Chest) rollLoot(table string, seed int32, opener *Player) {
	c.s.rollLoot(c.items[:c.halfSize()], table, seed, opener)
}

// rollLoot rolls a loot table into the slots of any container, as BDS fills chests, carts, pots
// and suspicious blocks alike; a seed of 0 draws a random one. opener is the player who opened the
// container, nil for none.
func (s *Host) rollLoot(slots []ItemStack, table string, seed int32, opener *Player) {
	if s.entityLoot == nil || !s.entityLoot.Has(table) {
		return
	}
	if seed == 0 {
		seed = rand.Int32() //nolint:gosec // gameplay randomness, as BDS draws a seed
	}
	rnd := containerLootRandom{wgrand.NewMT(uint32(seed))} //nolint:gosec // the seed's bits as saved
	ctx := s.lootContext(rnd)
	if opener != nil && opener.entity != nil {
		if r := opener.entity.Region(); r != nil {
			at := opener.eyeBlock()
			ctx.BiomeHasTag = func(tag string) bool { return s.biomeHasTag(r, at, tag) }
		}
	}
	var stacks []ItemStack
	for _, d := range s.entityLoot.Roll(table, ctx, nil) {
		stacks = append(stacks, s.lootStacks(d)...)
	}
	lootFill{s: s, items: slots, rnd: rnd}.fill(stacks)
}

// lootFill lays rolled loot out in the slots of a container.
type lootFill struct {
	s *Host
	// items are the container's slots, written in place.
	items []ItemStack
	rnd   containerLootRandom
}

// fill lays rolled stacks out in the empty slots as BDS does.
func (c lootFill) fill(stacks []ItemStack) {
	rnd := c.rnd
	slots := c.freeSlots()
	shuffleLoot(slots, rnd)
	stacks = splitLoot(stacks, len(slots), rnd)
	shuffleLoot(stacks, rnd)
	for i, st := range stacks {
		if len(slots) == 0 {
			c.pack(stacks[i:])
			return
		}
		last := len(slots) - 1
		c.items[slots[last]] = c.s.freshStack(st)
		slots = slots[:last]
	}
}

// pack finds room for the stacks that are left once every slot is taken, in the order BDS
// does: each goes onto the stacks of the same item, in a random order, and what is left of it
// into a slot that merging two other stacks frees. What finds no room is lost.
func (c lootFill) pack(left []ItemStack) {
	open := make([]int, 0, len(c.items))
	for slot := range c.items {
		open = append(open, slot)
	}
	for _, st := range left {
		open = slices.DeleteFunc(open, c.slotFull)
		onto := slices.DeleteFunc(slices.Clone(open), func(slot int) bool { return !c.items[slot].StacksWith(st) })
		shuffleLoot(onto, c.rnd)
		for _, slot := range onto {
			c.pour(&st, slot)
		}
		if st.Count == 0 {
			continue
		}
		open = slices.DeleteFunc(open, c.slotFull)
		if slot, ok := c.merge(open); ok {
			c.items[slot] = c.s.freshStack(st)
		}
	}
}

// merge frees one of the slots open by putting its stack onto another there, both picked at
// random as BDS picks them, and returns it; false when no two stacks fit in one slot.
func (c lootFill) merge(open []int) (int, bool) {
	into := slices.Clone(open)
	shuffleLoot(into, c.rnd)
	for _, to := range into {
		if len(open) < 2 || c.slotFull(to) {
			continue
		}
		from := slices.Clone(open)
		shuffleLoot(from, c.rnd)
		i := slices.IndexFunc(from, func(slot int) bool { return slot != to && c.items[slot].StacksWith(c.items[to]) })
		if i < 0 {
			continue
		}
		if c.pour(&c.items[from[i]], to); c.items[from[i]].Count == 0 {
			return from[i], true
		}
	}
	return 0, false
}

// slotFull reports whether the stack in a slot has no room for more of its item.
func (c lootFill) slotFull(slot int) bool {
	return c.items[slot].Count >= c.items[slot].MaxStack(c.s.reg)
}

// pour moves as much of st as fits onto the stack of the same item in slot to.
func (c lootFill) pour(st *ItemStack, to int) {
	n := min(c.items[to].MaxStack(c.s.reg)-c.items[to].Count, st.Count)
	c.items[to].Count += n
	st.Count -= n
}

// freeSlots lists the empty slots in order.
func (c lootFill) freeSlots() []int {
	var out []int
	for i, it := range c.items {
		if it.Empty() {
			out = append(out, i)
		}
	}
	return out
}

// shuffleLoot shuffles s front to back, each element swapping with a random one at or
// before it.
func shuffleLoot[T any](s []T, rnd containerLootRandom) {
	for i := 1; i < len(s); i++ {
		if j := rnd.below(i + 1); j != i {
			s[i], s[j] = s[j], s[i]
		}
	}
}

// splitLoot spreads stacks over more slots when there are more empty slots than single
// stacks: a random splittable stack (more than one item) loses 1 to half its count to a new
// stack, and each part stays splittable on a coin flip while it has two or more items.
// When nothing is split, the splittable stacks come first, before the single ones, as BDS
// orders them.
func splitLoot(stacks []ItemStack, slots int, rnd containerLootRandom) []ItemStack {
	var single, split []ItemStack
	for _, st := range stacks {
		switch {
		case st.Empty():
		case st.Count > 1:
			split = append(split, st)
		default:
			single = append(single, st)
		}
	}
	if slots-len(single) <= 0 {
		return append(split, single...)
	}
	for len(split) > 0 {
		i := int(rnd.Intn(int32(len(split)))) //nolint:gosec // a small stack count
		st := split[i]
		split = slices.Delete(split, i, i+1)
		n := uint8(1)
		if half := st.Count / 2; half > 0 {
			n = uint8(rnd.Intn(int32(half))) + 1 //nolint:gosec // under half a stack
		}
		part := st
		part.Count = n
		st.Count -= n
		for _, p := range [2]ItemStack{st, part} {
			if p.Count >= 2 && rnd.coin() {
				split = append(split, p)
			} else if !p.Empty() {
				single = append(single, p)
			}
		}
	}
	return single
}

// unpackHalves rolls the loot of both halves of a chest. opener is the player who opens it,
// nil when a hopper or a comparator looks inside.
func (c *Chest) unpackHalves(r *world.Region, opener *Player) {
	lead, follower := c.halves(r)
	for _, h := range [...]*Chest{lead, follower} {
		if h == nil || !hasLootTable(h.saved) {
			continue
		}
		if h.Warm(h.pos); !h.cold {
			h.unpackLoot(opener)
		}
	}
}

// hasLootTable reports whether the saved fields of a container still have a loot table to roll.
func hasLootTable(saved map[string]any) bool {
	table, _ := saved[nbtkey.LootTable].(string)
	return table != ""
}
