package player

import (
	"unicode/utf8"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Anvils, grindstones and Mending for players: their events, their actions of a stack request and
// what they do to the world. What the two stations make is in game/container.

// AnvilResult is what an anvil makes.
type AnvilResult = container.AnvilResult

// AnvilEvent fires when an anvil's result has passed BDS's checks. Cancel refuses it.
// Runs: owner of the player's entity.
type AnvilEvent struct {
	Cancellable
	Player        *Player
	First, Second ItemStack
	Name          string
	Out           AnvilResult
}

// OnAnvil listens to players using anvils.
func OnAnvil(s *Setup, fn func(e *AnvilEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.anvilEv, fn, p, opts...)
}

// GrindstoneResult is what a grindstone makes.
type GrindstoneResult = container.GrindstoneResult

// GrindstoneEvent fires when a grindstone's result has passed BDS's checks. Cancel
// refuses it. Runs: owner of the player's entity.
type GrindstoneEvent struct {
	Cancellable
	Player        *Player
	First, Second ItemStack
	Out           GrindstoneResult
}

// OnGrindstone listens to players using grindstones.
func OnGrindstone(s *Setup, fn func(e *GrindstoneEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.grindstoneEv, fn, p, opts...)
}

// useAnvil is what clicking an anvil does.
func (p *Player) useAnvil(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerAnvil, byte(protocol.ContainerTypeAnvil))
	return true
}

// useGrindstone is what clicking a grindstone does.
func (p *Player) useGrindstone(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerGrindstone, byte(protocol.ContainerTypeGrindstone))
	return true
}

// damageable reports whether an item has durability and is not marked unbreakable.
func (p *Player) damageable(s ItemStack) bool { return s.Damageable(p.maxDamage(s.Name)) }

// maxDamage is the item's durability.
func (p *Player) maxDamage(name string) int32 { return p.s.maxDamage(name) }

// maxDamage is an item's durability, 0 for none. Runs: anywhere.
func (s *Host) maxDamage(name string) int32 {
	g := s.game
	if d, ok := g.durability[name]; ok && d.MaxDamage > 0 {
		return int32(d.MaxDamage)
	}
	if r, ok := g.rules().repairable[name]; ok {
		return r.Max
	}
	return 0
}

// stationRules is the server as anvils, grindstones and crafting repairs ask it about items. Runs:
// anywhere.
type stationRules Host

// stations is the server's side of [container.ItemRules].
func (s *Host) stations() *stationRules { return (*stationRules)(s) }

// MaxDamage is an item's durability, 0 for none.
func (s *stationRules) MaxDamage(name string) int32 { return (*Host)(s).maxDamage(name) }

// RepairRule is the component rule that takes other as a repair of the item called name.
func (s *stationRules) RepairRule(name string, other ItemStack) *item.RepairRule {
	r, ok := s.game.rules().repairable[name]
	if !ok {
		return nil
	}
	var tags []string
	if t, ok := s.reg.Items.ByName(other.Name); ok {
		tags = t.Tags
	}
	return r.For(other.Name, tags)
}

// RepairedBy asks the materials set for an item.
func (s *stationRules) RepairedBy(name, material string) bool {
	return s.game.rules().repair[name][material]
}

// AddEnchants puts the enchantments of from on to by the adding rule.
func (s *stationRules) AddEnchants(to, from ItemStack) ItemStack {
	s.game.applyEnchants(&to, s.game.itemEnchants(from))
	return to
}

// EnchantWeight is what an item's enchantments are worth on an anvil.
func (s *stationRules) EnchantWeight(it ItemStack, book bool) int32 {
	return s.game.enchantWeight(s.game.itemEnchants(it), book)
}

// OnlyCurses leaves an item with the curses of inputs, added by the usual rule.
func (s *stationRules) OnlyCurses(it ItemStack, inputs ...ItemStack) (cursed ItemStack, curses int) {
	g := s.game
	l := enchantList{slot: g.rules().items[it.Name].Slot}
	for _, in := range inputs {
		in.EachEnchant(func(id, level int16) {
			if e, ok := g.enchant(id); ok && e.Curse {
				g.add(&l, EnchantLevel{ID: id, Level: level})
				curses++
			}
		})
	}
	return it.WithEnchants(l.lists[:]...), curses
}

// EnchantRefund is each enchantment's minimum cost at its level, curses paying nothing.
func (s *stationRules) EnchantRefund(it ItemStack) int32 {
	var sum int32
	it.EachEnchant(func(id, level int16) {
		if e, ok := s.game.enchant(id); ok && !e.Curse && e.MinCost != nil {
			sum += e.MinCost(int32(level))
		}
	})
	return sum
}

// vanillaAnvil is BDS's anvil with the numbers this player's are tuned to.
func vanillaAnvil(p *Player, first, second ItemStack, name string) AnvilResult {
	return container.VanillaAnvil(p.s.stations(), container.AnvilNumbers{
		TooExpensive:    int32(p.Tuning(TuneAnvilTooExpensive)),
		NameLimit:       int32(p.Tuning(TuneAnvilNameLimit)),
		StackCost:       int32(p.Tuning(TuneAnvilStackCost)),
		MergeBonus:      int32(p.Tuning(TuneAnvilMergeBonus)),
		RepairableBonus: int32(p.Tuning(TuneAnvilRepairableBonus)),
		MaterialShare:   int32(p.Tuning(TuneAnvilMaterialShare)),
		MergeCost:       int32(p.Tuning(TuneAnvilMergeCost)),
	}, container.AnvilUse{First: first, Second: second, Name: name, Creative: p.creative()})
}

// vanillaGrindstone is BDS's grindstone.
func vanillaGrindstone(p *Player, first, second ItemStack) GrindstoneResult {
	return container.VanillaGrindstone(p.s.stations(), int32(p.Tuning(TuneGrindstoneBonusShare)), first, second)
}

// craftAnvil is the anvil's action: the server works out the result by itself, and the
// actions that follow must use up what it says.
func (p *Player) craftAnvil(a *protocol.CraftRecipeOptionalStackRequestAction) (uint8, []slotRef) {
	st := &p.requests
	c := &st.craft
	if p.window.kind != ContainerAnvil {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	first, second := st.work.ui[container.AnvilFirst], st.work.ui[container.AnvilSecond]
	var name string
	if i := int(a.FilterStringIndex); i >= 0 && i < len(st.filter) {
		name = st.filter[i]
	}
	if utf8.RuneCountInString(name) > int(p.Tuning(TuneAnvilNameLength)) {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	g := p.s.game
	out := g.sys.Anvil(p, first, second, name)
	if out.Result.Empty() {
		return protocol.ItemStackResponseStatusInvalidCraftResultItem, nil
	}
	if g.anvilEv.Has() {
		e := AnvilEvent{Player: p, First: first, Second: second, Name: name, Out: out}
		g.anvilEv.fire(&e)
		if e.Cancelled() {
			return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
		}
		if !e.Out.Result.Same(out.Result) || e.Out.SecondUsed != out.SecondUsed {
			st.refresh = true
		}
		if out = e.Out; out.Result.Empty() {
			return protocol.ItemStackResponseStatusInvalidCraftResultItem, nil
		}
	}
	if out.TooExpensive || out.MinLevel > p.Level() {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	c.active, c.times = true, 1
	c.after.levels, c.after.anvilWear = out.Cost, true
	c.slots = append(c.slots, expectedSlot{container: protocol.ContainerAnvilInput, slot: container.AnvilFirst, item: first, left: first.Count})
	if out.SecondUsed > 0 && !second.Empty() {
		c.slots = append(c.slots, expectedSlot{container: protocol.ContainerAnvilMaterial, slot: container.AnvilSecond, item: second, left: out.SecondUsed})
	}
	c.results = append(c.results, craftResult{stack: out.Result, left: int32(out.Result.Count)})
	// As at a table: the client is sent the item the server made.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK, nil
}

// vanillaAnvilWear is BDS's wear after an anvil is used: out of creative, a chance to go a
// step down (a deprecated anvil counts as a whole one), a damaged one breaking with no
// drop. Whatever happens, those nearby hear it. A block no longer an anvil does nothing.
func vanillaAnvilWear(p *Player, r *world.Region, pos cube.Pos) {
	b, ok := r.Block(pos, 0)
	if !ok {
		p.s.log.Debug("anvil wear: block not loaded", "name", p.name, "pos", pos)
		return
	}
	blocks := p.s.reg.Blocks
	p.s.log.Debug("anvil wear", "name", p.name, "pos", pos, "block", blocks.Name(b), "creative", p.creative(), "chance", p.Tuning(TuneAnvilWearChance))
	next, ok := container.AnvilWorn(blocks.Name(b))
	if !ok {
		return
	}
	event := int32(packet.LevelEventSoundAnvilUsed)
	if !p.creative() && p.rng.Float32() < p.Tuning(TuneAnvilWearChance) {
		becomes := blocks.Air()
		if next == "" {
			event = packet.LevelEventSoundAnvilBroken
		} else if becomes, ok = blocks.StateID(next, blocks.States(b)); !ok {
			becomes = b
		}
		if becomes != b && r.SetBlock(pos, 0, becomes) {
			r.UpdateNeighbours(pos)
		}
		p.s.log.Debug("anvil wore", "name", p.name, "pos", pos, "becomes", blocks.Name(becomes))
	}
	levelEvent(r, pos, blockVec(pos), event, 0)
}

// craftGrindstone is the grindstone's action. The client names the price it expects,
// which must be the result's, and both inputs must be used up.
func (p *Player) craftGrindstone(a *protocol.CraftGrindstoneRecipeStackRequestAction) (uint8, []slotRef) {
	st := &p.requests
	c := &st.craft
	if p.window.kind != ContainerGrindstone {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress, nil
	}
	first, second := st.work.ui[container.GrindstoneFirst], st.work.ui[container.GrindstoneSecond]
	g := p.s.game
	out := g.sys.Grindstone(p, first, second)
	if out.Result.Empty() || out.Result.RepairCost() != a.Cost {
		return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
	}
	if g.grindstoneEv.Has() {
		e := GrindstoneEvent{Player: p, First: first, Second: second, Out: out}
		g.grindstoneEv.fire(&e)
		if e.Cancelled() {
			return protocol.ItemStackResponseStatusInvalidCraftRequest, nil
		}
		if !e.Out.Result.Same(out.Result) {
			st.refresh = true
		}
		if out = e.Out; out.Result.Empty() {
			return protocol.ItemStackResponseStatusInvalidCraftResultItem, nil
		}
	}
	c.active, c.times = true, 1
	if half := (int32(float32(out.Experience)*p.Tuning(TuneGrindstoneXPScale)) + 1) / 2; half > 0 {
		c.after.experience = half + p.rng.Int32N(half)
	}
	if !first.Empty() {
		c.slots = append(c.slots, expectedSlot{container: protocol.ContainerGrindstoneInput, slot: container.GrindstoneFirst, item: first, left: first.Count})
	}
	if !second.Empty() {
		c.slots = append(c.slots, expectedSlot{container: protocol.ContainerGrindstoneAdditional, slot: container.GrindstoneSecond, item: second, left: second.Count})
	}
	c.results = append(c.results, craftResult{stack: out.Result, left: int32(out.Result.Count)})
	// As at a table: the client is sent the item the server made.
	st.refresh = true
	return protocol.ItemStackResponseStatusOK, nil
}

// mendable is the player's held and worn items that can drink experience.
func (p *Player) mendable() []*ItemStack {
	g := p.s.game
	inv := &p.inventory
	var picks []*ItemStack
	consider := func(s *ItemStack) {
		if s.Empty() || s.Damage() <= 0 || !p.damageable(*s) {
			return
		}
		mends := false
		s.EachEnchant(func(id, level int16) {
			if e, ok := g.enchant(id); ok && e.Mends && level > 0 {
				mends = true
			}
		})
		if mends {
			picks = append(picks, s)
		}
	}
	consider(&inv.main[inv.held])
	consider(&inv.offhand[0])
	for i := range inv.armor {
		consider(&inv.armor[i])
	}
	return picks
}

// mendStack is BDS's sum: the item takes up to twice the value in repair, and half of
// what it took comes off the value. It returns what is left.
func mendStack(s *ItemStack, value int32) int32 {
	repair := min(value*2, s.Damage())
	*s = s.WithDamage(s.Damage() - repair)
	return value - repair/2
}

// mend is BDS's Mending as a player takes an orb: one mendable item, picked at random,
// drinks the orb's value. It returns what is left for the player.
func (p *Player) mend(value int32) int32 {
	picks := p.mendable()
	if len(picks) == 0 {
		return value
	}
	s := picks[0]
	if len(picks) > 1 && p.rng != nil {
		s = picks[p.rng.IntN(len(picks))]
	}
	value = mendStack(s, value)
	p.refreshItems()
	p.sendEquipment()
	return value
}
