package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/game/gameevent"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/world/cube"
)

// ProjectileLaunchEvent fires when a player, a mob or a dispenser launches a projectile (a
// throw, a bow or crossbow shot, a trident, a mob's shot), before it enters the world. Its spec,
// velocity and the rest may be changed. Cancelled, it never does: a player keeps what it threw
// or shot with, starts no cooldown and wears nothing (a crossbow's charge is spent all the
// same), a dispenser keeps its item. SpawnProjectile fires none. Runs: the region it launches
// from.
type ProjectileLaunchEvent struct {
	Cancellable
	Projectile *Projectile
	// Region is where it launches from.
	Region *world.Region
}

// OnProjectileLaunch listens to projectiles being launched.
func OnProjectileLaunch(s *Setup, fn func(e *ProjectileLaunchEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.projectileLaunchEv, fn, p, opts...)
}

// ProjectileHitEvent fires when a flying projectile hits a block, a player, a mob, an end
// crystal, a boat or minecart or another projectile, before anything comes of it. Cancelled, it flies on as if nothing were there: through
// an entity, which it never hits again, or on into the block. Runs: the projectile's region.
type ProjectileHitEvent struct {
	Cancellable
	Projectile *Projectile
	Region     *world.Region
	// Pos is where it hit.
	Pos mgl32.Vec3
	// Entity is the entity hit, nil when it hit Block. Player or Mob is set when the entity is
	// a player's or a mob's.
	Entity *world.Entity
	Player *Player
	Mob    *Mob
	Block  cube.Pos
}

// OnProjectileHit listens to projectiles hitting things.
func OnProjectileHit(s *Setup, fn func(e *ProjectileHitEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.projectileHitEv, fn, p, opts...)
}

// launchAllowed fires the projectile's ProjectileLaunchEvent from r: false if a listener
// refused it.
func (t *Projectile) launchAllowed(r *world.Region) bool {
	ev := &t.s.game.projectileLaunchEv
	if !ev.Has() {
		return true
	}
	e := ProjectileLaunchEvent{Projectile: t, Region: r}
	ev.fire(&e)
	return !e.Cancelled()
}

// launch puts the projectile from newProjectile in r's dimension unless a ProjectileLaunchEvent
// listener refuses it; false if one did.
func (t *Projectile) launch(r *world.Region) bool {
	if !t.launchAllowed(r) {
		return false
	}
	t.add(r)
	t.launched(r)
	return true
}

// launched is the vibration of the projectile being shot.
func (t *Projectile) launched(r *world.Region) {
	t.postGameEvent(r, world.GameEvent{ID: int32(gameevent.ProjectileShoot), Pos: t.start})
}

// landed is the vibration of the projectile hitting something: a block it hit counts as the
// block of the event, so wool hides it.
func (t *Projectile) landed(r *world.Region, hit projectileHit, kind projectileHitKind) {
	ev := world.GameEvent{ID: int32(gameevent.ProjectileLand), Pos: hit.pos}
	if kind == projectileHitBlock {
		ev.Block, ev.HasBlock = r.Block(hit.block, 0)
	}
	t.postGameEvent(r, ev)
}

// postGameEvent posts a game event the projectile caused, unless its shooter sneaks past.
func (t *Projectile) postGameEvent(r *world.Region, ev world.GameEvent) {
	if t.s.vibrationIgnored(r, gameevent.ID(ev.ID), t.owner.footing(), ev.Block, ev.HasBlock) {
		return
	}
	ev.Source = t
	r.PostGameEvent(ev)
}

// hitAllowed fires the ProjectileHitEvent of hit: false if a listener refused it, and then an
// entity it hit is one it flies through.
func (t *Projectile) hitAllowed(r *world.Region, hit projectileHit, kind projectileHitKind) bool {
	ev := &t.s.game.projectileHitEv
	if !ev.Has() {
		return true
	}
	e := ProjectileHitEvent{Projectile: t, Region: r, Pos: hit.pos, Block: hit.block}
	if kind == projectileHitEntity {
		e.Entity, e.Player, e.Mob = hit.entity, hit.player, hit.mob
	}
	ev.fire(&e)
	if !e.Cancelled() {
		return true
	}
	if kind == projectileHitEntity {
		t.pierced = append(t.pierced, hit.entity)
	}
	return false
}

// Owner is the player that shot it, nil for none, or while they are offline for one loaded from
// disk. Runs: its region.
func (t *Projectile) Owner() *Player {
	if p := t.ownerOnline(); p != nil {
		return p
	}
	return t.owner
}

// Shooter is the mob that shot it, nil for none. Runs: its region.
func (t *Projectile) Shooter() *Mob { return t.shooter }

// Position is where it is, or where it starts while its launch is being decided. Runs: its
// region.
func (t *Projectile) Position() mgl32.Vec3 {
	if t.entity == nil {
		return t.start
	}
	return t.entity.Position()
}

// Critical reports a critical arrow (a full draw, a crossbow's), which hits harder. Runs: its
// region.
func (t *Projectile) Critical() bool { return t.critical }

// SetCritical makes it critical or not. Runs: its region.
func (t *Projectile) SetCritical(on bool) {
	if t.critical == on {
		return
	}
	t.critical = on
	if t.entity != nil && !t.gone {
		t.sendFlags(t.entity)
	}
}

// Stuck is the block it is stuck in, false while it flies. Runs: its region.
func (t *Projectile) Stuck() (cube.Pos, bool) { return t.stuckAt, t.stuck }

// Remove takes it out of the world. Runs: its region.
func (t *Projectile) Remove() {
	if t.entity != nil && !t.gone {
		t.s.entityRemoved(t.entity, RemoveCommand)
		t.remove(t.entity)
	}
}
