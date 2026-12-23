package player

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/block/blockuse"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
)

// Pets sleeping on their owner's bed, as BDS 1.26.60's bed block entity: it holds the one
// pet that claimed the bed. The claim is cleared when the owner lies down; when the owner
// gets up without being forced (the night was slept through), the pet's
// minecraft:on_wake_with_owner runs, and the claim is cleared either way. BDS forces every
// wake but the morning wake of all sleepers: leaving by hand, hurt, death, teleport and a
// broken bed give no gift.

// ownerPlayer is the player with the unique ID in r, nil if there is none.
func (s *Host) ownerPlayer(r *world.Region, owner behavior.ID) *Player {
	if owner == behavior.NoID {
		return nil
	}
	sc := s.scratch()
	defer sc.done()
	sc.list = r.AppendEntities(sc.list)
	for _, e := range sc.list {
		if p, ok := e.Owner().(*Player); ok && behavior.ID(e.UniqueID()) == owner {
			return p
		}
	}
	return nil
}

// OwnerSleeping implements mob.Env.
func (s *Host) OwnerSleeping(r *world.Region, owner behavior.ID) bool {
	p := s.ownerPlayer(r, owner)
	return p != nil && p.sleep.info.Load()&sleepAsleep != 0
}

// OwnerBed implements mob.Env.
func (s *Host) OwnerBed(r *world.Region, owner behavior.ID) (bed, other behavior.Pos, ok bool) {
	p := s.ownerPlayer(r, owner)
	if p == nil || p.sleep.info.Load()&sleepAsleep == 0 {
		return bed, other, false
	}
	head := p.sleep.bed
	b, loaded := r.Block(head, 0)
	if !loaded || !blockuse.IsBed(s.reg.Blocks, b) {
		return bed, other, false
	}
	foot := blockuse.BedOther(s.reg.Blocks, head, b)
	if f, loaded := r.Block(foot, 0); !loaded || !blockuse.IsBed(s.reg.Blocks, f) {
		return bed, other, false
	}
	return toBehaviorPos(head), toBehaviorPos(foot), true
}

// ClaimBed implements mob.Env.
func (s *Host) ClaimBed(r *world.Region, bed behavior.Pos, pet behavior.ID) bool {
	be, ok := r.BlockEntity(cube.Pos{int(bed.X), int(bed.Y), int(bed.Z)})
	if !ok {
		return false
	}
	e, ok := be.(*bedEntity)
	return ok && e.pet.CompareAndSwap(int64(behavior.NoID), int64(pet))
}

// clearBedPet takes the claim off the bed with its head at head and returns the pet that
// had it, NoID for none.
func clearBedPet(r *world.Region, head cube.Pos) behavior.ID {
	be, ok := r.BlockEntity(head)
	if !ok {
		return behavior.NoID
	}
	e, ok := be.(*bedEntity)
	if !ok {
		return behavior.NoID
	}
	return behavior.ID(e.pet.Swap(int64(behavior.NoID)))
}

// wakePet is the bed's part of the owner getting up: an unforced wake runs the claiming
// pet's on_wake_with_owner.
func (p *Player) wakePet(r *world.Region, head cube.Pos, forced bool) {
	pet := clearBedPet(r, head)
	if forced || pet == behavior.NoID {
		return
	}
	if o := p.s.Mob(r, pet); o != nil {
		o.WakeWithOwner()
	}
}

// toBehaviorPos is a block position as the entity library has it.
func toBehaviorPos(p cube.Pos) behavior.Pos {
	return behavior.Pos{X: int32(p[0]), Y: int32(p[1]), Z: int32(p[2])} //nolint:gosec // block coordinates fit int32
}

// petSleepInteraction is the EntityInteract event's interaction type for a pet lying down
// on its owner's bed.
const petSleepInteraction = 14

// PetSleeps implements mob.Env: as BDS 1.26.60, the owner alone gets an EntityInteract
// event naming the pet, its type, its variant and its colour. Runs: Apply.
func (s *Host) PetSleeps(r *world.Region, owner behavior.ID, pet *mob.Mob) {
	p := s.ownerPlayer(r, owner)
	if p == nil {
		return
	}
	t, _ := s.reg.EntityTypes.ByName(pet.Type())
	p.send(&packet.Event{
		EntityRuntimeID: p.entity.UniqueID(),
		UsePlayerID:     true,
		Event: &protocol.EntityInteractEvent{
			InteractedEntityID:    int64(pet.ID()),
			InteractionType:       petSleepInteraction,
			InteractionEntityType: t.RuntimeID & 0xff,
			EntityVariant:         pet.Variant(),
			EntityColour:          uint8(pet.Color() & 0xf), //nolint:gosec // masked to a colour
		},
	})
}
