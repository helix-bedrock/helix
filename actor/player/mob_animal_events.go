package player

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
)

// TameEvent is a player about to tame Mob: the roll with the item it fed took. Cancel it and
// the try fails as a lost roll does, the item still used. Runs: the player's region.
type TameEvent struct {
	Cancellable
	Player *Player
	Mob    *Mob
}

// OnTame listens to players taming mobs.
func OnTame(s *Setup, fn func(e *TameEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.tameEv, fn, p, opts...)
}

// BreedEvent is Mob and Partner about to have Baby, made but not yet in the world; Breeder
// is the player who fed them, nil for none or one not in the region. Cancel it and no baby
// comes: the parents still leave love. Runs: the mob's region.
type BreedEvent struct {
	Cancellable
	Region  *world.Region
	Pos     mgl32.Vec3
	Mob     *Mob
	Partner *Mob
	Baby    *Mob
	Breeder *Player
}

// OnBreed listens to mobs having babies by breeding.
func OnBreed(s *Setup, fn func(e *BreedEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.breedEv, fn, p, opts...)
}

// MayTame implements mob.TameHooks: the TameEvent of the player taming the mob.
func (m *Mob) MayTame(_ *mob.Mob, player behavior.Actor) bool {
	ev := &m.s.game.tameEv
	if !ev.Has() {
		return true
	}
	r := m.entity.Region()
	if r == nil {
		return true
	}
	p := m.s.ownerPlayer(r, player.ID())
	if p == nil {
		return true
	}
	e := TameEvent{Player: p, Mob: m}
	ev.fire(&e)
	return !e.Cancelled()
}

// breedAllowed fires the BreedEvent of m having baby with the partner and love cause of b:
// false if a listener refused it.
func (m *Mob) breedAllowed(r *world.Region, baby *Mob, partner, cause behavior.ID) bool {
	ev := &m.s.game.breedEv
	if !ev.Has() {
		return true
	}
	e := BreedEvent{Region: r, Pos: m.entity.Position(), Mob: m, Baby: baby, Breeder: m.s.ownerPlayer(r, cause)}
	if o, ok := m.s.entityByID(r, partner).(*Mob); ok {
		e.Partner = o
	}
	ev.fire(&e)
	return !e.Cancelled()
}
