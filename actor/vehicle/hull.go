package vehicle

// hurtTicks is how many ticks a boat or cart shakes after a hit.
const hurtTicks = 10

// What a boat and a cart take, from BDS 1.26.60; the cart's numbers measured on 1.26.70.
const (
	// boatIntegrity is what a boat starts with and comes back to.
	boatIntegrity = 40
	// boatHitScale is how much integrity a point of damage takes off a boat (1.21.3 took one).
	boatHitScale = 10
	// cartNewIntegrity is what a cart starts with and cartIntegrity what it comes back to once
	// hits took it below.
	cartNewIntegrity = 40
	cartIntegrity    = 20
	// cartHitScale is how much integrity a point of damage takes off a cart.
	cartHitScale = 8
)

// Hull is how much more a boat or cart takes before it breaks, and how it shakes from the last hit.
// The caller breaks it, once a hit left it [Hull.Broken].
type Hull struct {
	// hurt counts down the ticks it shakes, side is the way it shakes: 1 or -1, 0 before the first hit.
	hurt, side int32
	// integrity is what is left of it, none or below for a broken one.
	integrity int32
	// rest is the integrity it comes back to, a point a tick.
	rest int32
	// scale is the integrity a point of damage takes.
	scale float32
	// mendsBroken is whether it comes back when nothing is left of it and it did not break.
	mendsBroken bool
}

// BoatHull is the hull of a new boat.
func BoatHull() Hull { return Hull{integrity: boatIntegrity, rest: boatIntegrity, scale: boatHitScale} }

// CartHull is the hull of a new cart.
func CartHull() Hull {
	return Hull{integrity: cartNewIntegrity, rest: cartIntegrity, scale: cartHitScale, mendsBroken: true}
}

// Shaking is how many ticks it still shakes, and the way it does: 1 or -1, 0 before the first hit.
func (h *Hull) Shaking() (ticks, side int32) { return h.hurt, h.side }

// Integrity is what is left of it.
func (h *Hull) Integrity() int32 { return h.integrity }

// Broken reports nothing left of it.
func (h *Hull) Broken() bool { return h.integrity <= 0 }

// Shake makes it shake the other way than the last time.
func (h *Hull) Shake() {
	h.side = -h.side
	if h.side == 0 {
		h.side = 1
	}
	h.hurt = hurtTicks
}

// Hit is a hit that does damage: it shakes, and less is left of it.
func (h *Hull) Hit(damage float32) {
	h.Shake()
	h.integrity = int32(float32(h.integrity) - damage*h.scale)
}

// Mend is one tick without a hit: the shaking wears off and the integrity comes back. True when
// anything changed.
func (h *Hull) Mend() bool {
	changed := false
	if h.hurt > 0 {
		h.hurt--
		changed = true
	}
	if h.integrity < h.rest && (h.mendsBroken || !h.Broken()) {
		h.integrity++
		changed = true
	}
	return changed
}
