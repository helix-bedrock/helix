package player

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// Hookable is what a fishing hook catches and pulls, as measured on BDS 1.26.70: players, mobs
// and armour stands, boats, minecarts, lit TNT and End crystals. Dropped items, experience orbs,
// arrows and NPCs are flown past.
type Hookable interface {
	Moving
	// hookEntity is its entity, nil outside the world.
	hookEntity() *world.Entity
	// hookBox is its box, false when it cannot be caught or is gone or dead.
	hookBox() (lo, hi mgl32.Vec3, ok bool)
	// hookedBy is the hook catching it: BDS hurts it without damage.
	hookedBy(h *FishingHook, r *world.Region)
}

var (
	_ Hookable = (*Player)(nil)
	_ Hookable = (*Mob)(nil)
	_ Hookable = (*Boat)(nil)
	_ Hookable = (*Minecart)(nil)
	_ Hookable = (*PrimedTNT)(nil)
	_ Hookable = (*EndCrystal)(nil)
)

// targetThere reports the hook's target alive and in the world.
func (h *FishingHook) targetThere() bool {
	_, _, ok := h.target.hookBox()
	return ok
}

func (p *Player) hookEntity() *world.Entity { return p.entity }

func (p *Player) hookBox() (lo, hi mgl32.Vec3, ok bool) {
	if p.entity == nil || p.dead() {
		return lo, hi, false
	}
	return p.BlastBox()
}

// hookedBy pushes the player away from the angler, as it does a mob, and not in a game without pvp.
func (p *Player) hookedBy(h *FishingHook, r *world.Region) {
	if h.owner == nil || h.owner == p || !h.s.rules().PVP {
		return
	}
	feet, _ := h.owner.placeFrom(r)
	p.projectileKnockback(p.feet().Sub(feet), h.vel, tunedPush(p), 0)
}

func (m *Mob) hookEntity() *world.Entity { return m.entity }

// hookBox leaves out NPCs and the ender dragon, which BDS takes out of what can be fished.
func (m *Mob) hookBox() (lo, hi mgl32.Vec3, ok bool) {
	if t := m.m.Type(); t == entityname.Npc || t == entityname.EnderDragon {
		return lo, hi, false
	}
	return m.BlastBox()
}

// hookedBy pushes the mob away from the angler, wherever the hook came from (measured on BDS 1.26.70
// with an angler who moved while it flew), and it may turn on them.
func (m *Mob) hookedBy(h *FishingHook, r *world.Region) {
	if h.owner != nil && m.hurtHarmless(r, h.owner, behavior.NoID, causeProjectile) {
		feet, _ := h.owner.placeFrom(r)
		m.knockAway(feet, tunedPush(h.owner), h.owner.Tuning(TuneKnockbackLiftScale))
	}
}

func (b *Boat) hookEntity() *world.Entity { return b.entity }

func (b *Boat) hookBox() (lo, hi mgl32.Vec3, ok bool) { return b.BlastBox() }

// hookedBy does nothing: a boat takes no harm.
func (b *Boat) hookedBy(*FishingHook, *world.Region) {}

// Velocity is the boat's speed in blocks a tick. Runs: the boat's region.
func (b *Boat) Velocity() mgl32.Vec3 { return b.motion.Vel }

// SetVelocity replaces the boat's speed. Runs: the boat's region.
func (b *Boat) SetVelocity(v mgl32.Vec3) { b.motion.Vel = v }

// Pull sets the boat's speed toward to (see [PullVelocity]). Runs: the boat's region.
func (b *Boat) Pull(to mgl32.Vec3, scale float32) {
	if b.entity != nil {
		b.SetVelocity(PullVelocity(b.entity.Position(), to, scale))
	}
}

func (m *Minecart) hookEntity() *world.Entity { return m.entity }

func (m *Minecart) hookBox() (lo, hi mgl32.Vec3, ok bool) { return m.BlastBox() }

// hookedBy does nothing: a cart takes no harm.
func (m *Minecart) hookedBy(*FishingHook, *world.Region) {}

// Pull sets the cart's speed toward to (see [PullVelocity]). Runs: the cart's region.
func (m *Minecart) Pull(to mgl32.Vec3, scale float32) {
	if m.entity != nil {
		m.SetVelocity(PullVelocity(m.entity.Position(), to, scale))
	}
}

func (t *PrimedTNT) hookEntity() *world.Entity { return t.entity }

func (t *PrimedTNT) hookBox() (lo, hi mgl32.Vec3, ok bool) { return t.BlastBox() }

// hookedBy does nothing: lit TNT takes no harm.
func (t *PrimedTNT) hookedBy(*FishingHook, *world.Region) {}

// Velocity is the TNT's speed in blocks a tick. Runs: its region.
func (t *PrimedTNT) Velocity() mgl32.Vec3 { return t.vel }

// SetVelocity replaces the TNT's speed and shows it. Runs: its region.
func (t *PrimedTNT) SetVelocity(v mgl32.Vec3) {
	t.vel = v
	pushed(t.entity, v)
}

// Pull sets the TNT's speed toward to (see [PullVelocity]). Runs: its region.
func (t *PrimedTNT) Pull(to mgl32.Vec3, scale float32) {
	if t.entity != nil {
		t.SetVelocity(PullVelocity(t.entity.Position(), to, scale))
	}
}

func (c *EndCrystal) hookEntity() *world.Entity { return c.entity }

func (c *EndCrystal) hookBox() (lo, hi mgl32.Vec3, ok bool) { return c.BlastBox() }

// hookedBy sets the crystal off.
func (c *EndCrystal) hookedBy(h *FishingHook, _ *world.Region) { c.Hurt(0, h.owner) }

// Velocity is none: a crystal does not move, and nothing moves it.
func (c *EndCrystal) Velocity() mgl32.Vec3 { return mgl32.Vec3{} }

// SetVelocity does nothing.
func (c *EndCrystal) SetVelocity(mgl32.Vec3) {}

// Pull does nothing.
func (c *EndCrystal) Pull(mgl32.Vec3, float32) {}
