package player

import (
	"maps"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/identifier"
	"github.com/helix-bedrock/helix-data/itemname"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/helix/game/loot"
	"github.com/helix-bedrock/helix/game/trade"
	"github.com/helix-bedrock/helix/internal/nbtnum"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/nbt"
	"github.com/helix-bedrock/protocol/packet"
)

// Villager trading as on BDS: offers made from the trade table (game/trade), priced when a player
// opens the window (price), traded through the item stack request's craft, the experience and
// tiers a trade gives, the daily restock, and the save.
// The offers belong to the economy_trade_table component: a villager that loses its
// profession loses the component, and so its offers, which is how breaking a job site rerolls an
// unlocked villager's trades.

// BDS's trading numbers.
const (
	// tradeWindowType is UpdateTrade's window type.
	tradeWindowType = 15
	// tradeOpenSound is the level sound the villager plays when the window opens, and
	// tradeSound / tradeSoundAlone the one after a trade, with and without a trading player.
	tradeOpenSound  = packet.SoundEventHaggle
	tradeSound      = packet.SoundEventHaggleYes
	tradeSoundAlone = packet.SoundEventHaggleIdle
	// tradeSlotA and tradeSlotB are the trade window's two ingredient slots in the UI.
	tradeSlotA = 4
	tradeSlotB = 5
)

// villagerTrades is a villager's trading.
type villagerTrades struct {
	// Offers are its trades.
	trade.Offers
	// resupplied is set once trade_resupply restocked; it clears when the component goes.
	resupplied bool
	// levelTimer counts down a level up's reward for levelPlayer.
	levelTimer  int32
	levelPlayer behavior.ID
	// player is the player in the window, nil for none.
	player *Player
}

// tickTrades keeps a villager's offers in step with its trade component: none without it
// (a reroll), generated when it appears or its table changes, restocked when
// trade_resupply appears, and a level up's reward after its wait. Runs: the mob's apply.
func (o *Mob) tickTrades(r *world.Region) {
	if o.cured {
		o.cureDiscounts()
	}
	cfg := o.m.TradeTable()
	if cfg == nil {
		if o.trades != nil {
			o.closeTrade()
			o.trades = nil
			o.m.SetTradeWants(nil)
		}
		return
	}
	if o.trades == nil && o.persisting != nil {
		o.adoptPersisting()
	}
	if o.trades == nil || o.trades.Path != cfg.Table && len(o.trades.List) == 0 {
		o.generateTrades(cfg.Table)
	} else if o.trades.Path != cfg.Table {
		// BDS keeps offers whose saved table path is empty, and regenerates for another table.
		if o.trades.Path == "" {
			o.trades.Path = cfg.Table
			o.setLastTier(o.s.tradeTables[cfg.Table])
		} else {
			o.generateTrades(cfg.Table)
		}
	}
	t := o.trades
	switch on := o.m.Resupplying(); {
	case on && !t.resupplied:
		t.Restock()
		o.syncTradeWants()
		t.resupplied = true
	case !on:
		t.resupplied = false
	}
	if t.player == nil && t.levelTimer > 0 {
		if t.levelTimer--; t.levelTimer == 0 {
			// The village standing BDS adds is not kept: villages have none, and no price reads it.
			if t.levelPlayer != behavior.NoID && o.m.HasVillage() {
				o.m.ActorEvent(packet.ActorEventVillagerHappy, 0)
			}
			o.m.AddEffect(int(EffectRegeneration), trade.LevelUpRegeneration, 0)
			t.levelPlayer = behavior.NoID
		}
	}
	if p := t.player; p != nil && (p.entity == nil || p.entity.Region() != r || p.window.kind != ContainerTrade || p.window.trader != o) {
		o.endTrade()
	}
}

// generateTrades makes a new offer list from the table.
func (o *Mob) generateTrades(path string) {
	s := o.s
	t := &villagerTrades{Offers: trade.Offers{Path: path}, levelPlayer: behavior.NoID}
	if old := o.trades; old != nil {
		t.Riches, t.player = old.Riches, old.player
	}
	o.trades = t
	table := s.tradeTables[path]
	if table == nil {
		s.log.Debug("trade table not found", "type", o.m.Type(), "table", path)
		o.syncTradeWants()
		return
	}
	t.List, t.TierExp = table.Make(offerMaker{o})
	o.setLastTier(table)
	o.syncTradeWants()
}

// setLastTier gives the mob the last tier of the table its offers are from, which is not saved:
// without it the client shows no level and no trade raises it. A nil table changes nothing.
func (o *Mob) setLastTier(table *trade.Table) {
	if table == nil {
		return
	}
	last := int32(max(len(table.Tiers)-1, 0)) //nolint:gosec // few tiers
	o.m.SetMaxTradeTier(last)
	if o.m.TradeTier() > last {
		o.m.SetTradeTier(last)
	}
}

// offerMaker is a mob its offers are made for (trade.Trader). Runs: the mob's region.
type offerMaker struct {
	// o is the villager or wandering trader.
	o *Mob
}

// NextInt draws from the mob's random numbers.
func (w offerMaker) NextInt(n int32) int32 { return w.o.m.Rand().NextInt(n) }

// Test runs a filter on the mob.
func (w offerMaker) Test(f *definition.Filter) bool { return w.o.m.Test(f) }

// NextNetID numbers an offer.
func (w offerMaker) NextNetID() int32 { return w.o.s.nextTradeID() }

// TradeItem makes a stack of a trade's item, and logs one that is not known.
func (w offerMaker) TradeItem(name string, aux int16, count int32) (ItemStack, bool) {
	st, ok := w.o.s.tradeItem(name, aux, count)
	if !ok {
		w.o.s.log.Debug("trade item not known", "item", name, "aux", aux)
	}
	return st, ok
}

// nextTradeID is the number clients name the next offer by.
func (s *Host) nextTradeID() int32 { return s.tradeIDs.Next() }

// TradeFunction runs one give function and returns what it does to the price.
func (w offerMaker) TradeFunction(st *ItemStack, f *trade.Function) (c trade.Cost) {
	o := w.o
	rnd := o.m.Rand()
	switch identifier.Short(f.Function) {
	case loot.FunctionEnchantWithLevels:
		level := f.Levels.Min + rnd.NextInt(max(f.Levels.Max-f.Levels.Min, 0)+1)
		*st = o.s.EnchantItem(*st, level, 0, f.Treasure)
		c.Extra = level
	case loot.FunctionRandomDye:
		dyed := *st
		dyed.Tag = maps.Clone(st.Tag)
		if dyed.Tag == nil {
			dyed.Tag = map[string]any{}
		}
		dyed.Tag[item.CustomColorTag] = int32(trade.RandomColour(rnd)) //nolint:gosec // ARGB bits
		if o.s.keepsColour(dyed) {
			*st = dyed
		}
	case loot.FunctionRandomAuxValue:
		st.Meta = int16(f.Values.Min + rnd.NextInt(max(f.Values.Max-f.Values.Min, 0)+1)) //nolint:gosec // aux values are small
	case loot.FunctionSetPotion:
		for id := int32(0); ; id++ {
			p, ok := o.s.Potion(id)
			if !ok {
				break
			}
			if p.Name == f.ID {
				st.Meta = int16(id) //nolint:gosec // potion IDs are small
				if st.Name == itemname.Arrow {
					st.Meta++
				}
				break
			}
		}
	case loot.FunctionExplorationMap:
		*st = o.s.explorerMapItem(*st, f.Destination)
	case loot.FunctionEnchantBookForTrading:
		c.Price = o.enchantBookForTrading(st, f)
	}
	return c
}

// enchantBookForTrading puts a random enchantment books may have (Lootable) on the book at a random
// level and returns its price, doubled for a treasure enchantment and then capped at the book's
// stack size.
func (o *Mob) enchantBookForTrading(st *ItemStack, f *trade.Function) int32 {
	var pool []Enchantment
	for _, e := range o.s.Enchantments() {
		if e.Lootable && !e.Disabled {
			pool = append(pool, e)
		}
	}
	if len(pool) == 0 {
		return 0
	}
	rnd := o.m.Rand()
	e := pool[rnd.NextInt(int32(len(pool)))] //nolint:gosec // small
	level := e.MinLevel + rnd.NextInt(max(e.MaxLevel-e.MinLevel, 0)+1)
	cost := f.BookPrice(level, rnd.NextInt)
	if e.Treasure {
		cost = min(cost*2, int32(st.MaxStack(o.s.reg)))
	}
	if st.Name == itemname.Book {
		st.Name = itemname.EnchantedBook
	}
	*st = st.WithEnchant(e.ID, int16(level)) //nolint:gosec // enchantment levels are small
	return cost
}

// syncTradeWants tells the mob what its offers want, for trade_interest.
func (o *Mob) syncTradeWants() {
	var w []mob.TradeWant
	if o.trades != nil {
		w = make([]mob.TradeWant, 0, len(o.trades.List))
		for _, off := range o.trades.List {
			w = append(w, mob.TradeWant{BuyA: behaviorItem(off.BuyA), BuyB: behaviorItem(off.BuyB), Sell: behaviorItem(off.Sell), Tier: off.Tier, Uses: off.Uses, MaxUses: off.MaxUses})
		}
	}
	o.m.SetTradeWants(w)
}

// price is an offer's count of its first item for the player: demand, the cured discounts and
// Hero of the Village.
func (o *Mob) price(p *Player, off *trade.Offer) uint8 {
	discounts := o.curedPrice(off)
	if amp, ok := p.Effect(EffectVillageHero); ok {
		discounts += off.HeroDiscount(amp)
	}
	return off.Price(discounts, int32(off.BuyA.MaxStack(o.s.reg)))
}

// openTrade opens the villager's trade window for the player (the interaction):
// it records the player, prices the offers for it, sends UpdateTrade and plays the haggle
// sound. False when the villager does not trade now: no table, a baby, or a player trading
// already, be it the same one. One that was just hit trades.
func (p *Player) openTrade(r *world.Region, o *Mob) bool {
	if !o.m.HasTradeTable() || o.m.Baby() || o.m.Dead() {
		return false
	}
	if o.trades == nil {
		o.tickTrades(r)
	}
	t := o.trades
	if t == nil || t.player != nil || len(t.List) == 0 {
		return false
	}
	if p.window.open {
		p.leaveWindow(r, true)
	}
	if p.uiReturnIn != 0 {
		p.returnUIItems()
	}
	w := &p.window
	w.nextID()
	w.open, w.kind, w.inv, w.trader = true, ContainerTrade, nil, o
	w.window, w.openTicks = byte(tradeWindowType), 0
	w.dim = r.Dimension()
	t.player = p
	o.m.SetTradingPlayer(behavior.ID(p.entity.UniqueID()))
	for i := range t.List {
		t.List[i].BuyA.Count = o.price(p, &t.List[i])
	}
	p.sendTrade(o)
	o.Sound(o.m, tradeOpenSound, o.m.Eyes())
	p.flush()
	return true
}

// sendTrade sends the villager's offers to the player.
func (p *Player) sendTrade(o *Mob) {
	t := o.trades
	data, err := nbt.MarshalEncoding(t.NBT(true), nbt.NetworkLittleEndian)
	if err != nil {
		p.s.log.Debug("trade offers not encoded", "err", err)
		return
	}
	name := ""
	if cfg := o.m.TradeTable(); cfg != nil {
		name = cfg.DisplayName
	}
	p.send(&packet.UpdateTrade{
		WindowID: p.window.id, WindowType: tradeWindowType,
		TradeTier: o.m.TradeTier(), VillagerUniqueID: o.entity.UniqueID(), EntityUniqueID: p.entity.UniqueID(),
		DisplayName: name, NewTradeUI: true, DemandBasedPrices: true, SerialisedOffers: data,
	})
}

// endTrade forgets the player in the villager's window.
func (o *Mob) endTrade() {
	if o.trades == nil {
		return
	}
	o.trades.player = nil
	o.m.SetTradingPlayer(behavior.NoID)
}

// traderHere reports whether the villager of the player's trade window is in the player's region: one of them
// may have gone to another since the window was last looked at. Runs: the player's region.
func (p *Player) traderHere() bool {
	o := p.window.trader
	return o != nil && o.entity != nil && p.entity != nil && p.entity.Region() != nil && o.entity.Region() == p.entity.Region()
}

// closeTrade closes the window of the player trading with the villager.
func (o *Mob) closeTrade() {
	if o.trades == nil || o.trades.player == nil {
		return
	}
	p := o.trades.player
	o.endTrade()
	if p.entity == nil || p.entity.Region() != o.entity.Region() {
		// One who just moved to another region closes its window itself on its next tick.
		return
	}
	if p.window.kind == ContainerTrade && p.window.trader == o {
		p.CloseWindow()
	}
}

// tradeCraft is a trade under way in a stack request: what the offer still wants
// consumed, A then B.
type tradeCraft struct {
	index int
	want  [2]ItemStack
	left  [2]int32
	auto  bool
}

// craftTrade starts a trade from the window (CraftHandlerTrade): the offer named by its
// network ID, unlocked and not used up; then the request must consume its price and take
// its item.
func (p *Player) craftTrade(netID uint32, times uint8, auto bool) uint8 {
	c := &p.requests.craft
	if c.active {
		return protocol.ItemStackResponseStatusRequestAlreadyInProgress
	}
	o := p.window.trader
	if !p.traderHere() || o.trades == nil || o.gone || o.m.Dead() {
		return protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	times = max(times, 1)
	t := o.trades
	idx := -1
	for i := range t.List {
		if uint32(t.List[i].NetID) == netID { //nolint:gosec // net IDs are positive
			idx = i
			break
		}
	}
	if idx < 0 {
		return protocol.ItemStackResponseStatusFailedToFindRecipeByNetId
	}
	off := &t.List[idx]
	if off.Tier > o.m.TradeTier() || off.Uses+int32(times) > off.MaxUses {
		return protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	if !p.tradeAllowed(o, off, times) {
		return protocol.ItemStackResponseStatusInvalidCraftRequest
	}
	tc := &tradeCraft{index: idx, auto: auto}
	tc.want[0], tc.left[0] = off.BuyA, int32(off.BuyA.Count)*int32(times)
	if !off.BuyB.Empty() {
		tc.want[1], tc.left[1] = off.BuyB, int32(off.BuyB.Count)*int32(times)
	}
	c.active, c.auto, c.times, c.trade = true, false, times, tc
	sell := p.s.freshStack(off.Sell)
	c.results = append(c.results, craftResult{stack: sell, left: int32(off.Sell.Count) * int32(times)})
	c.after.trade, c.after.tradeTimes = idx+1, times
	return protocol.ItemStackResponseStatusOK
}

// consumedTrade checks items taken for a trade: from the trade slots, or from the
// inventory for a trade the client fills itself, of an item the offer wants.
func (p *Player) consumedTrade(src slotRef, used ItemStack) uint8 {
	tc := p.requests.craft.trade
	switch src.kind {
	case protocol.ContainerTradeTwoIngredientOne, protocol.ContainerTradeTwoIngredientTwo:
	case containerCombined:
		if !tc.auto {
			return protocol.ItemStackResponseStatusConsumedItemNotAllowed
		}
	default:
		return protocol.ItemStackResponseStatusConsumedItemNotAllowed
	}
	for i := range tc.want {
		w := tc.want[i]
		if w.Empty() || tc.left[i] <= 0 || w.Name != used.Name || w.Meta != used.Meta {
			continue
		}
		if int32(used.Count) > tc.left[i] {
			return protocol.ItemStackResponseStatusConsumedTooMuchFromSlot
		}
		tc.left[i] -= int32(used.Count)
		return protocol.ItemStackResponseStatusOK
	}
	return protocol.ItemStackResponseStatusMismatchSlotExpectedConsumedItem
}

// tradeDone reports every wanted item consumed.
func (tc *tradeCraft) done() bool { return tc.left[0] <= 0 && tc.left[1] <= 0 }

// afterTrade is notifyTrade for each trade the request made: uses, the haggle sound, then
// for an adult the experience and tier, riches for emeralds and the experience orbs.
func (p *Player) afterTrade(index int, times uint8) {
	o := p.window.trader
	if o == nil || o.trades == nil || index < 0 || index >= len(o.trades.List) || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	t := o.trades
	for range times {
		off := &t.List[index]
		off.Uses++
		sound := tradeSoundAlone
		if t.player != nil {
			sound = tradeSound
		}
		o.Sound(o.m, sound, o.m.Eyes())
		if o.m.Baby() {
			continue
		}
		orbs := trade.OrbsBase + o.m.Rand().NextInt(trade.OrbsRandom)
		if tier := o.m.TradeTier(); tier < o.m.MaxTradeTier() {
			exp := o.m.TradeExperience() + off.TraderExp
			o.m.SetTradeExperience(exp)
			if next := t.TierFor(exp); next > tier {
				t.levelTimer, t.levelPlayer = trade.LevelUpTicks, behavior.ID(p.entity.UniqueID())
				orbs += trade.LevelUpOrbs
				o.m.SetTradeTier(next)
			}
		}
		if off.BuyA.Name == itemname.Emerald {
			t.Riches += int32(off.BuyA.Count)
		}
		if off.RewardExp {
			p.s.SpawnExperience(r, o.entity.Position(), orbs)
		}
		if off.Discounted() {
			p.awardAchievement(protocol.AchievementBuyLowSellHigh)
		}
	}
	// A new tier is not sent again: the client opens it by the experience the offers came with.
	o.syncTradeWants()
}

// Carried shows the item trade_interest holds up (mob.ShowHooks): only those who see the
// villager get it; the villager's real hand stays as it was.
func (o *Mob) Carried(m *mob.Mob) {
	pk := o.handPacket(mob.EquipMainhand)
	if it := m.Equipment(mob.EquipMainhand); !it.Empty() {
		if st, ok := o.s.tradeItem(it.Name, it.Aux, 1); ok {
			pk.NewItem = st.NetworkShown(o.s.reg)
		}
	}
	o.entity.Send(pk)
}

// TradeEvent is a player about to trade with Mob, a villager or a wandering trader: BuyA and
// BuyB (empty for none) for Sell, Times over. Cancel it and the trade is refused: the
// player's items stay where they are. Runs: the player's region.
type TradeEvent struct {
	Cancellable
	Player     *Player
	Mob        *Mob
	BuyA, BuyB ItemStack
	Sell       ItemStack
	Times      uint8
}

// OnTrade listens to players trading with villagers and wandering traders.
func OnTrade(s *Setup, fn func(e *TradeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.tradeEv, fn, p, opts...)
}

// tradeAllowed fires the TradeEvent of the player trading off with o times over: false if a
// listener refused it.
func (p *Player) tradeAllowed(o *Mob, off *trade.Offer, times uint8) bool {
	ev := &p.s.game.tradeEv
	if !ev.Has() {
		return true
	}
	e := TradeEvent{Player: p, Mob: o, BuyA: off.BuyA, BuyB: off.BuyB, Sell: off.Sell, Times: times}
	ev.fire(&e)
	return !e.Cancelled()
}

func behaviorItem(s ItemStack) behavior.Item {
	if s.Empty() {
		return behavior.Item{}
	}
	return behavior.Item{Name: s.Name, Aux: s.Meta, Count: int32(s.Count)}
}

// tradeItem makes a stack of a trade's item. A block item has its block's own state and no aux value, whatever
// the table says: "birch_log:2" is from before the logs were blocks of their own.
func (s *Host) tradeItem(name string, aux int16, count int32) (ItemStack, bool) {
	if count <= 0 {
		return ItemStack{}, false
	}
	it, ok := s.NewItem(name, int(count), aux)
	if it.Block != nil {
		it.Meta = 0
	}
	return it, ok
}

// saveTrades writes the trade component and the trade data as BDS saves them.
func (o *Mob) saveTrades(data map[string]any) {
	if tier := o.m.TradeTier(); tier != 0 || o.trades != nil {
		data[tradeKeyTier] = tier
		data[tradeKeyExp] = o.m.TradeExperience()
	}
	if p := o.persisting; p != nil {
		data[tradeKeyPersisting] = p.NBT(false)
		data[tradeKeyPersistRich] = p.Riches
	}
	if o.trades == nil {
		return
	}
	o.saveCured(data)
	data[tradeKeyOffers] = o.trades.NBT(false)
	data[tradeKeyRiches] = o.trades.Riches
	if o.m.Resupplying() {
		data[tradeKeyResupplied] = nbtnum.Bool(o.trades.resupplied)
	} else {
		delete(data, tradeKeyResupplied)
	}
	data[tradeKeyTablePath] = o.trades.Path
}

// loadTrades reads them back.
func (o *Mob) loadTrades(data map[string]any) {
	if v, ok := data[tradeKeyTier].(int32); ok {
		o.m.SetTradeTier(v)
	}
	if v, ok := data[tradeKeyExp].(int32); ok {
		o.m.SetTradeExperience(v)
	}
	if tag, ok := data[tradeKeyPersisting].(map[string]any); ok {
		kept := trade.FromNBT(tag, o.s.nextTradeID)
		kept.Riches, _ = data[tradeKeyPersistRich].(int32)
		o.persisting = &kept
	}
	tag, ok := data[tradeKeyOffers].(map[string]any)
	if !ok {
		return
	}
	t := &villagerTrades{Offers: trade.FromNBT(tag, o.s.nextTradeID), levelPlayer: behavior.NoID}
	t.Riches, _ = data[tradeKeyRiches].(int32)
	t.Path, _ = data[tradeKeyTablePath].(string)
	resupplied, _ := data[tradeKeyResupplied].(uint8)
	t.resupplied = resupplied != 0
	o.trades = t
	o.setLastTier(o.s.tradeTables[t.Path])
	o.loadCured(data)
	o.syncTradeWants()
}

// The saved keys of a trader.
const (
	tradeKeyOffers    = "Offers"
	tradeKeyRiches    = "Riches"
	tradeKeyTablePath = "TradeTablePath"
	tradeKeyTier      = "TradeTier"
	tradeKeyExp       = "TradeExperience"
	// tradeKeyResupplied is set in a villager's save once its trade_resupply restocked, so
	// loading it does not restock again.
	tradeKeyResupplied = "HasResupplied"
)
