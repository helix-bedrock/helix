package player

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
func (p *Player) tradeAllowed(o *Mob, off *tradeOffer, times uint8) bool {
	ev := &p.s.game.tradeEv
	if !ev.Has() {
		return true
	}
	e := TradeEvent{Player: p, Mob: o, BuyA: off.buyA, BuyB: off.buyB, Sell: off.sell, Times: times}
	ev.fire(&e)
	return !e.Cancelled()
}
