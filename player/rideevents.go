package player

// MountEvent is a player about to get on Vehicle with a use: a *Boat, a *Minecart, a *Cushion
// or a *Mob it rides (a horse, a pig, a strider). Cancel it and the player stays off. Runs: the
// player's region.
type MountEvent struct {
	Cancellable
	Player  *Player
	Vehicle any
}

// OnMount listens to players getting on boats, minecarts, cushions and mobs.
func OnMount(s *Setup, fn func(e *MountEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.mountEv, fn, p, opts...)
}

// LeashEvent is a player about to tie Mob to itself with the lead in its hand, taking it from
// whatever held it when the mob lets its lead be taken. Cancel it and nothing happens; the
// lead stays in the player's hand. Runs: the player's region.
type LeashEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
}

// OnLeash listens to players leashing mobs.
func OnLeash(s *Setup, fn func(e *LeashEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.leashEv, fn, p, opts...)
}

// UnleashEvent is a player about to take its lead off Mob, which drops the lead. Cancel it and
// the mob stays tied. Runs: the player's region.
type UnleashEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
}

// OnUnleash listens to players taking their leads off mobs.
func OnUnleash(s *Setup, fn func(e *UnleashEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.unleashEv, fn, p, opts...)
}

// mountAllowed fires the MountEvent of the player getting on v: false if a listener refused
// it.
func (p *Player) mountAllowed(v any) bool {
	ev := &p.s.game.mountEv
	if !ev.Has() {
		return true
	}
	e := MountEvent{Player: p, Vehicle: v}
	ev.fire(&e)
	return !e.Cancelled()
}

// leashAllowed fires the LeashEvent (tie) or UnleashEvent of the player and o: false if a
// listener refused it.
func (p *Player) leashAllowed(o *Mob, tie bool) bool {
	g := p.s.game
	if tie {
		if !g.leashEv.Has() {
			return true
		}
		e := LeashEvent{Player: p, Mob: o}
		g.leashEv.fire(&e)
		return !e.Cancelled()
	}
	if !g.unleashEv.Has() {
		return true
	}
	e := UnleashEvent{Player: p, Mob: o}
	g.unleashEv.fire(&e)
	return !e.Cancelled()
}

// DismountEvent is a player about to get off Vehicle, by sneaking or the leave button: a *Boat, a *Minecart, a
// *Cushion or a *Mob. Cancel it and the player stays seated. Runs: the player's region.
type DismountEvent struct {
	Cancellable
	Player  *Player
	Vehicle any
}

// OnDismount listens to players getting off what they ride.
func OnDismount(s *Setup, fn func(e *DismountEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.dismountEv, fn, p, opts...)
}

// dismountAllowed fires the DismountEvent of the player getting off v: false if a listener
// refused it.
func (p *Player) dismountAllowed(v any) bool {
	ev := &p.s.game.dismountEv
	if !ev.Has() {
		return true
	}
	e := DismountEvent{Player: p, Vehicle: v}
	ev.fire(&e)
	return !e.Cancelled()
}
