package mob

import "github.com/helix-bedrock/entity/behavior"

// A tamed cat sleeping on its owner's bed (pet_sleep_with_owner) and its gift on waking, as
// BDS 1.26.60: the bed's block entity holds the one pet that claimed it; when the owner
// sleeps through to morning, that pet's minecraft:on_wake_with_owner runs (a cat's adds
// cat_gift_for_owner, whose drop_item_for leaves the gift).

// onWakeWithOwner is the event component run on the pet in the bed when its owner wakes.
const onWakeWithOwner = "minecraft:on_wake_with_owner"

// The mob runs pet_sleep_with_owner.
var _ behavior.PetSleeper = (*Mob)(nil)

// OwnerBed implements behavior.PetSleeper.
func (m *Mob) OwnerBed() (bed, other behavior.Pos, ok bool) {
	if m.v.r == nil {
		return bed, other, false
	}
	return m.rt.Env.OwnerBed(m.v.r, m.owner)
}

// OwnerSleeping implements behavior.PetSleeper.
func (m *Mob) OwnerSleeping() bool {
	return m.v.r != nil && m.rt.Env.OwnerSleeping(m.v.r, m.owner)
}

// ClaimBed implements behavior.PetSleeper.
func (m *Mob) ClaimBed(bed behavior.Pos) bool {
	return m.v.r != nil && m.rt.Env.ClaimBed(m.v.r, bed, m.ID())
}

// TellOwner implements behavior.PetSleeper. BDS sends the owner an event packet that only
// feeds the client's own statistics; Helix sends none of those yet.
func (m *Mob) TellOwner() {}

// SetExactPathEnd implements behavior.PetSleeper: the path's last node counts as reached
// only within the squared distance reach2.
func (m *Mob) SetExactPathEnd(reach2 float32) { m.nv.SetLastNodeReach(reach2) }

// SetPathSpeed implements behavior.PetSleeper.
func (m *Mob) SetPathSpeed(s float32) {
	if n := m.Nav(); n != nil {
		n.SetSpeed(s)
	}
}

// SetHeadYaw implements behavior.PetSleeper.
func (m *Mob) SetHeadYaw(yaw float32) { m.headYaw = yaw }

// WakeWithOwner runs the mob's minecraft:on_wake_with_owner: its owner woke in the bed it
// claimed. Runs: owner of the mob's region, outside the think phase.
func (m *Mob) WakeWithOwner() { m.fire(onWakeWithOwner, nil) }
