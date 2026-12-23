package player

import (
	"slices"

	"github.com/helix-bedrock/helix/game/ride"
	"github.com/helix-bedrock/helix/world"
)

// hitVehicle is a boat or minecart as a projectile hits it.
type hitVehicle interface {
	vehicle
	Blastable
	// Hurt damages it, by a player or nil, and reports whether it broke.
	Hurt(r *world.Region, damage float32, by *Player) bool
}

var (
	_ hitVehicle = (*Boat)(nil)
	_ hitVehicle = (*Minecart)(nil)
)

// ridesIn reports whether who shot the projectile sits in v: it flies out of that one.
func (t *Projectile) ridesIn(v hitVehicle) bool {
	seats := v.riders()
	if seats == nil {
		return false
	}
	return t.owner != nil && seats.Has(t.owner) ||
		t.shooter != nil && slices.Contains(seats.Riders(), ride.Rider(t.shooter.m))
}

// hitVehicle is hitting a boat or minecart: as measured on BDS 1.26.70 it takes the
// projectile's damage as from a player's hit, and one that burns sets off a TNT minecart at
// once instead.
func (t *Projectile) hitVehicle(r *world.Region, v hitVehicle) {
	if m, ok := v.(*Minecart); ok && m.spec.tnt && t.burning() {
		m.prime(0)
		return
	}
	if t.spec.DamageOnly != "" {
		return
	}
	if damage := projectileDamage(t.spec, t.vel.Len(), t.power, t.critical); damage > 0 {
		v.Hurt(r, damage, t.owner)
		if t.spec.StopOnHurt {
			t.tridentHurt()
		}
	}
}
