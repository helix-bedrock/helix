package player

// FoodReason is why a player's hunger changes.
type FoodReason int

// The food reasons.
const (
	// FoodEaten is a food eaten or a slice of cake.
	FoodEaten FoodReason = iota
	// FoodBurnt is exhaustion burning a point of hunger.
	FoodBurnt
	// FoodPeaceful is the peaceful difficulty giving hunger back.
	FoodPeaceful
)

// FoodEvent fires when a player's hunger is about to change from playing: a food eaten,
// exhaustion burning it, or the peaceful difficulty giving it back. Cancelled, it stays as it
// was; Hunger, what it becomes, may be changed (it is kept within 0 and the most the player
// holds). SetFood fires none. Runs: the player's region.
type FoodEvent struct {
	Cancellable
	Player *Player
	// Was is the hunger before, Hunger what it becomes.
	Was, Hunger float32
	Reason      FoodReason
}

// OnFood listens to players' hunger changing.
func OnFood(s *Setup, fn func(e *FoodEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.foodEv, fn, p, opts...)
}

// hungerTo is what the player's hunger goes to from was for reason: to, unless a FoodEvent
// listener changes it or keeps was.
func (p *Player) hungerTo(was, to float32, reason FoodReason) float32 {
	ev := &p.s.game.foodEv
	if to == was || !ev.Has() {
		return to
	}
	e := FoodEvent{Player: p, Was: was, Hunger: to, Reason: reason}
	ev.fire(&e)
	if e.Cancelled() {
		return was
	}
	// The hunger attribute keeps it within 0 and the most the player holds.
	return e.Hunger
}

// Exhaust costs the player amount exhaustion, as running, jumping or fighting does: once it
// reaches TuneExhaustStep, that much is taken off and a point of saturation burns, or of
// hunger once there is no saturation (not on peaceful). Nothing in creative or spectator.
// Runs: the player's region.
func (p *Player) Exhaust(amount float32) {
	p.s.game.sys.Exhaust(p, amount)
	p.flush()
}
