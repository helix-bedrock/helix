package player

import (
	"encoding/json"
	"fmt"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/component"
	"github.com/helix-bedrock/helix-data/data"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/ride"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Shoulders, as BDS 1.26.60: a player is a vehicle too. Its minecraft:rideable gives it two
// seats that only tamed parrots take (find_mount brings them), one on each shoulder. The
// player keeps them in the ride package's Vehicle and puts its riders in their seats after
// each of its moves. A parrot gets off when the player's jump ends no higher than it
// began, when the player dies or leaves, and when it is no longer in the player's region.
// The save keeps the parrots' IDs; the first comes back on the shoulder when it is near.

// typeParrot is the parrot's identifier, which the player's canAddPassenger tests.
const typeParrot = "minecraft:parrot"

// The save keys of the shoulder riders. BDS writes the second rider under a key it does
// not read back, so only the first returns; Helix writes and reads the same keys.
const (
	leftShoulderTag      = "LeftShoulderRiderID"
	rightShoulderSaveTag = "RightShoulderPassengerID"
	rightShoulderLoadTag = "RightShoulderRiderID"
)

// shoulderReturnReach is how near a saved shoulder rider must be to get back on.
const shoulderReturnReach = 10

// shoulders is a player's state as a vehicle.
type shoulders struct {
	seats *ride.Vehicle
	// pending are the saved riders' IDs still to get back on, NoID for none.
	pending [2]behavior.ID
	// jumping is set from a jump's start to its end, and jumpY is the feet's height then.
	jumping bool
	jumpY   float32
}

// vanillaShoulderRules reads the player definition's minecraft:rideable.
func vanillaShoulderRules() (ride.Rules, error) {
	var r ride.Rules
	defs, err := data.Entities()
	if err != nil {
		return r, err
	}
	var def struct {
		Entity struct {
			Components map[string]json.RawMessage `json:"components"`
		} `json:"minecraft:entity"`
	}
	if err := json.Unmarshal(defs["minecraft:player"], &def); err != nil {
		return r, fmt.Errorf("player: rideable: %w", err)
	}
	raw, ok := def.Entity.Components["minecraft:rideable"]
	if !ok {
		return r, nil
	}
	obj, err := component.ParseObject(raw)
	if err != nil {
		return r, fmt.Errorf("player: rideable: %w", err)
	}
	mob.RideRules((&component.Context{}).RideableConfig(obj), &r)
	return r, nil
}

// shoulderSeats is the player's seats, made from the server's rules the first time.
func (p *Player) shoulderSeats() *ride.Vehicle {
	if p.shoulder.seats == nil {
		p.shoulder.seats = ride.New(&p.s.game.shoulderRules)
	}
	return p.shoulder.seats
}

// mayCarry is the player's canAddPassenger, as BDS: not a spectator; not a parrot that another
// online player owns; then the rideable rules (its families, a free seat).
func (p *Player) mayCarry(rider *mob.Mob) bool {
	if p.entity == nil || p.dead() || p.gameMode == GameModeSpectator || rider.Dead() {
		return false
	}
	if rider.Type() == typeParrot {
		if owner := rider.Owner(); owner != behavior.NoID && behavior.ID(p.uniqueID) != owner {
			for _, o := range p.s.Online() {
				if behavior.ID(o.uniqueID) == owner {
					return false
				}
			}
		}
	}
	// Mobs ask while they think, so a player not yet carrying anything is asked through
	// empty seats of its own rules, not given its seats here.
	seats := p.shoulder.seats
	if seats == nil {
		return ride.New(&p.s.game.shoulderRules).CanAdd(rider)
	}
	return !seats.Has(rider) && seats.CanAdd(rider)
}

// AcceptsPlayerRider implements mob.PlayerMountHooks.
func (m *Mob) AcceptsPlayerRider(rider *mob.Mob, player behavior.ID) bool {
	r := m.entity.Region()
	if r == nil {
		return false
	}
	p := m.s.ownerPlayer(r, player)
	return p != nil && p.mayCarry(rider)
}

// MountPlayer implements mob.PlayerMountHooks.
func (m *Mob) MountPlayer(rider *mob.Mob, player behavior.ID) bool {
	r := m.entity.Region()
	if r == nil {
		return false
	}
	p := m.s.ownerPlayer(r, player)
	if p == nil || !p.mayCarry(rider) || !p.shoulderSeats().Add(rider) {
		return false
	}
	p.showShoulderLinks()
	p.placeShoulderRiders()
	return true
}

// DismountPlayer implements mob.PlayerMountHooks.
func (m *Mob) DismountPlayer(rider *mob.Mob, player behavior.ID) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	if p := m.s.ownerPlayer(r, player); p != nil {
		if p.shoulder.seats != nil && p.shoulder.seats.Remove(rider) {
			p.hideShoulderLink(rider)
		}
		return
	}
	// Not a player: a boat or minecart that pulled the mob in.
	if v, ok := m.s.entityByID(r, player).(vehicle); ok && v.riders() != nil && v.riders().Remove(rider) {
		e := v.rideEntity()
		e.Send(&packet.SetActorLink{EntityLink: ride.Link(e.UniqueID(), rider.RideID(), protocol.EntityLinkRemove)})
	}
}

// showShoulderLinks tells the player and those who see it who rides it, after a rider got
// on: as BDS, every rider's link again, the first as the rider and the second as a passenger.
func (p *Player) showShoulderLinks() {
	for i, r := range p.shoulder.seats.Riders() {
		pk := &packet.SetActorLink{EntityLink: ride.Link(p.uniqueID, r.RideID(), ride.LinkKind(i))}
		p.entity.Send(pk)
		p.send(pk)
	}
}

// hideShoulderLink tells the player and those who see it that the rider got off.
func (p *Player) hideShoulderLink(rider *mob.Mob) {
	pk := &packet.SetActorLink{EntityLink: ride.Link(p.uniqueID, rider.RideID(), protocol.EntityLinkRemove)}
	p.entity.Send(pk)
	p.send(pk)
}

// tickShoulders is the player's part as a vehicle after its move: saved riders that are
// near get back on, riders gone from its region get off, a jump that ends no higher than
// it began throws parrots off, and the rest sit in their seats. Region tick of the player.
func (p *Player) tickShoulders(jumped, onGround bool) {
	if p.entity == nil {
		return
	}
	p.returnShoulderRiders()
	p.shoulderJump(jumped, onGround)
	if p.shoulder.seats == nil || len(p.shoulder.seats.Riders()) == 0 {
		return
	}
	if p.dead() {
		p.dropShoulderRiders()
		return
	}
	r := p.entity.Region()
	all := p.shoulder.seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		rm, ok := all[i].(*mob.Mob)
		if !ok {
			continue
		}
		if o, isMob := p.s.entityByID(r, rm.ID()).(*Mob); !isMob || o.gone || rm.Dead() {
			p.shoulder.seats.Remove(rm)
			p.hideShoulderLink(rm)
			if isMob && !o.gone {
				rm.StopRiding()
			}
		}
	}
	p.placeShoulderRiders()
}

// shoulderJump is BDS's jump end for the player's parrots: when a jump ends no
// higher than it began, every parrot on the player gets off. Helix ends a jump when the
// player is back on the ground.
func (p *Player) shoulderJump(jumped, onGround bool) {
	feet := p.entity.Position()[1] - eyeHeight
	if jumped && !p.shoulder.jumping {
		p.shoulder.jumping, p.shoulder.jumpY = true, feet
		return
	}
	if !p.shoulder.jumping || !onGround {
		return
	}
	p.shoulder.jumping = false
	if p.shoulder.jumpY-feet < 0 || p.shoulder.seats == nil {
		return
	}
	all := p.shoulder.seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		if rm, ok := all[i].(*mob.Mob); ok && rm.Type() == typeParrot {
			rm.StopRiding()
		}
	}
}

// placeShoulderRiders puts each rider in its seat, from the player's position (its eyes,
// as BDS's actor position) turned with its body.
func (p *Player) placeShoulderRiders() {
	at, yaw := p.entity.Position(), p.entity.Rotation().Yaw
	for _, rr := range p.shoulder.seats.Riders() {
		if rm, ok := rr.(*mob.Mob); ok {
			seat := p.shoulder.seats.Data(rm)
			rm.SetSeat(seat)
			pos := ride.Position(at, yaw, seat.Offset)
			rm.Seated(vec(pos), yaw)
		}
	}
}

// dropShoulderRiders lets every rider off where it is: the player died or is leaving.
func (p *Player) dropShoulderRiders() {
	if p.shoulder.seats == nil {
		return
	}
	all := p.shoulder.seats.Riders()
	for i := len(all) - 1; i >= 0; i-- {
		if rm, ok := all[i].(*mob.Mob); ok {
			rm.StopRiding()
		}
	}
}

// returnShoulderRiders seats the saved riders once they are in the player's region, as
// a loaded player's tick in BDS: each that the player may carry and that is within 10 blocks
// gets on; the ID is dropped either way once the rider was found.
func (p *Player) returnShoulderRiders() {
	r := p.entity.Region()
	for i, id := range p.shoulder.pending {
		if id == behavior.NoID {
			continue
		}
		o, ok := p.s.entityByID(r, id).(*Mob)
		if !ok || o.gone {
			continue
		}
		p.shoulder.pending[i] = behavior.NoID
		if p.mayCarry(o.m) && o.entity.Position().Sub(p.entity.Position()).Len() < shoulderReturnReach {
			o.m.RidePlayer(behavior.ID(p.uniqueID))
		}
	}
}

// saveShoulders writes the riders' IDs, first rider first.
func (p *Player) saveShoulders(data map[string]any) {
	delete(data, leftShoulderTag)
	delete(data, rightShoulderSaveTag)
	if p.shoulder.seats == nil {
		return
	}
	all := p.shoulder.seats.Riders()
	if len(all) > 0 {
		data[leftShoulderTag] = all[0].RideID()
	}
	if len(all) > 1 {
		data[rightShoulderSaveTag] = all[1].RideID()
	}
}

// loadShoulders keeps the saved riders' IDs until they are near.
func (p *Player) loadShoulders(data map[string]any) {
	p.shoulder.pending = [2]behavior.ID{behavior.NoID, behavior.NoID}
	for i, k := range [...]string{leftShoulderTag, rightShoulderLoadTag} {
		if id, ok := data[k].(int64); ok && id != 0 {
			p.shoulder.pending[i] = behavior.ID(id)
		}
	}
}
