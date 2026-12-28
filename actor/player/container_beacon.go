package player

import (
	"maps"

	"github.com/helix-bedrock/helix/game/container"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// Beacons as blocks in the world: what they look at and whom they give their effects, and the
// payment of their screen. Their layers, tiers and saved fields are in game/container.

// Beacon is a beacon's block entity.
type Beacon struct {
	container.Beacon
	// s is the server it is on.
	s *Host
	// saved is what was loaded of it that Helix does not know.
	saved map[string]any
	// chunk is the chunk it is in.
	chunk world.ChunkHandle
	// found is the update's buffer of entities near it.
	found []*world.Entity
	// given is the update's buffer of what it gives them.
	given []ActiveEffect
}

// loadBeacon brings back a saved beacon.
func (s *Host) loadBeacon(saved map[string]any) *Beacon {
	b := &Beacon{s: s, saved: maps.Clone(saved)}
	b.Load(b.saved)
	return b
}

// BindBlockEntity keeps the chunk the beacon is in.
func (b *Beacon) BindBlockEntity(h world.ChunkHandle) { b.chunk = h }

// SaveData is what BDS saves of a beacon: its two effects.
func (b *Beacon) SaveData(pos cube.Pos) map[string]any {
	m := maps.Clone(b.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityBeacon
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	b.Save(m)
	return m
}

// NetworkData is what is saved: the screen shows the effects from it.
func (b *Beacon) NetworkData(pos cube.Pos) map[string]any { return b.SaveData(pos) }

// TickBlockEntity is BDS's tick: an update every 80 ticks.
func (b *Beacon) TickBlockEntity(r *world.Region, pos cube.Pos) {
	if b.Due() {
		b.update(r, pos)
	}
}

// update counts the layers, checks the beam, plays the sound of a beacon turning on or off
// and gives the effects.
func (b *Beacon) update(r *world.Region, pos cube.Pos) {
	blocks := b.s.reg.Blocks
	levels, loaded := container.CountBeaconLayers(func(dx, dy, dz int) (string, bool) {
		id, ok := r.Block(pos.Add(cube.Pos{dx, dy, dz}), 0)
		if !ok {
			return "", false
		}
		return blocks.Name(id), true
	})
	active := loaded && b.s.beamClear(r, pos)
	switched, full := b.SetLevels(levels)
	if full {
		b.s.awardNear(r, blockVec(pos), beaconAwardReach, protocol.AchievementBeaconator)
	}
	if switched {
		name := packet.SoundEventBeaconActivate
		if levels <= 0 {
			name = packet.SoundEventBeaconDeactivate
		}
		playSound(r, pos, soundEvent{name: name, pos: blockVec(pos), extra: -1}, nil)
	}
	if active && levels > 0 {
		b.applyEffects(r, pos)
	}
}

// beamClear is whether the column above is loaded to the top and no opaque block but
// bedrock stops the beam.
func (s *Host) beamClear(r *world.Region, pos cube.Pos) bool {
	top := r.Dimension().Range().Max()
	for y := pos[1] + 1; y <= top; y++ {
		id, ok := r.Block(cube.Pos{pos[0], y, pos[2]}, 0)
		if !ok {
			return false
		}
		if container.StopsBeam(s.reg.Blocks.Name(id), s.reg.Blocks.Properties(id).LightDampening) {
			return false
		}
	}
	return true
}

// applyEffects gives the players in reach what the beacon gives. Spectators get nothing, as
// measured on BDS 1.26.70.
func (b *Beacon) applyEffects(r *world.Region, pos cube.Pos) {
	b.given = b.AppendGiven(b.given[:0])
	if len(b.given) == 0 {
		return
	}
	at, reach := blockVec(pos), b.Reach()
	b.found = r.AppendEntitiesIn(b.found[:0], at[0]-reach, at[2]-reach, at[0]+reach, at[2]+reach)
	defer clear(b.found)
	for _, e := range b.found {
		p, ok := e.Owner().(*Player)
		if !ok || p.dead() || p.spectating() || !b.InReach(e.Position(), at) {
			continue
		}
		for _, give := range b.given {
			p.GiveEffect(give)
		}
		p.flush()
	}
}

// useBeacon opens the beacon's screen.
func (p *Player) useBeacon(r *world.Region, u *BlockUse) bool {
	p.openStation(r, u, ContainerBeacon, byte(protocol.ContainerTypeBeacon))
	return true
}

// beaconPayment is a payment a running request made, set on the beacon once it passes.
type beaconPayment struct {
	pending            bool
	primary, secondary int32
	// consumed is set once the request used the payment up.
	consumed bool
}

// payBeacon is BDS 1.26.60's beacon payment action: an open beacon, a primary
// from 1 to 38 whose tier the layers reach, a secondary only with four layers, and an item
// in the payment slot. The item must be consumed by the request's own actions. Nothing stops
// a beacon whose effects are already chosen from being paid again for new ones.
func (p *Player) payBeacon(a *protocol.BeaconPaymentStackRequestAction) (uint8, []slotRef) {
	r := p.entity.Region()
	if p.window.kind != ContainerBeacon || r == nil {
		return protocol.ItemStackResponseStatusError, nil
	}
	be, ok := r.BlockEntity(p.window.pos)
	b, isBeacon := be.(*Beacon)
	if !ok || !isBeacon {
		return protocol.ItemStackResponseStatusError, nil
	}
	if !b.MayChoose(a.PrimaryEffect, a.SecondaryEffect) {
		return protocol.ItemStackResponseStatusError, nil
	}
	pay := p.requests.work.ui[container.BeaconPayment]
	if pay.Empty() || !container.IsBeaconPayment(pay.Name) {
		return protocol.ItemStackResponseStatusError, nil
	}
	p.requests.beacon = beaconPayment{pending: true, primary: a.PrimaryEffect, secondary: a.SecondaryEffect}
	return protocol.ItemStackResponseStatusOK, nil
}

// consumeBeaconPayment is the consume of the payment that follows a payment action.
func (p *Player) consumeBeaconPayment(a *protocol.ConsumeStackRequestAction) (uint8, []slotRef, bool) {
	if !p.requests.beacon.pending || a.Source.Container.ContainerID != protocol.ContainerBeaconPayment {
		return 0, nil, false
	}
	src, ok := p.validate(a.Source, true)
	if !ok || a.Count == 0 || a.Count > src.stack.Count {
		return protocol.ItemStackResponseStatusInvalidRemovedAmount, nil, true
	}
	src.stack.Count -= a.Count
	if src.stack.Count == 0 {
		*src.stack = ItemStack{}
	}
	p.requests.beacon.consumed = true
	return protocol.ItemStackResponseStatusOK, []slotRef{src}, true
}

// beaconPaid is BDS's endRequest check: a payment leaves the slot empty. Helix's own rule,
// beyond BDS: it was used up, not moved elsewhere, as every real screen does.
func (p *Player) beaconPaid() bool {
	pay := &p.requests.beacon
	return !pay.pending || pay.consumed && p.requests.work.ui[container.BeaconPayment].Empty()
}

// commitBeacon sets a passed payment's effects on the beacon (BDS's postRequest).
func (p *Player) commitBeacon() {
	pay := p.requests.beacon
	p.requests.beacon = beaconPayment{}
	// A player without an entity (joining, between dimensions) has no beacon open.
	if !pay.pending || p.entity == nil {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	be, ok := r.BlockEntity(p.window.pos)
	b, isBeacon := be.(*Beacon)
	if !ok || !isBeacon {
		return
	}
	b.Choose(pay.primary, pay.secondary)
	b.chunk.Changed()
	r.SendBlockEntity(p.window.pos)
}
