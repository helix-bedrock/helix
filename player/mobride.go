package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix/mob"
	"github.com/helix-bedrock/helix/ride"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Riding mobs, as BDS 1.26.60: a mob with minecraft:rideable is a vehicle like a minecart
// (riding.go). Its seats live on the mob (mob/ride.go), which seats mob riders itself; the
// engine seats players, shows the links and lands those who get off. A tamed, saddled horse
// whose rider steers it is client-predicted, as in BDS: the rider's client moves it and Helix takes its place, as for boats.

// flagSaddled is the actor flag of a saddled mob; a client-predicted horse needs it and
// flagTamed.
const flagSaddled = 8

// horseTypes are the mobs with BDS's HorseFlagComponent: the Horse actor class.
var horseTypes = map[string]bool{
	"minecraft:horse": true, "minecraft:donkey": true, "minecraft:mule": true,
	"minecraft:skeleton_horse": true, "minecraft:zombie_horse": true,
}

func (m *Mob) riders() *ride.Vehicle { return m.m.Seats() }

func (m *Mob) rideEntity() *world.Entity { return m.entity }

// away and keeperGone make a ridden mob a seatKeeper: a player who leaves the game on it
// rides it again when back, as BDS keeps riders in the mob's LinksTag.
func (m *Mob) away() *[]int64 { return &m.awayIDs }

func (m *Mob) keeperGone() bool { return m.gone || m.m.Dead() }

func (m *Mob) rideMoved() mgl32.Vec3 {
	b := m.m.Body()
	return mglVec(b.Pos).Sub(mglVec(b.PrevPos))
}

func (m *Mob) rideTop() float32 { return m.m.Body().Box.Max.Y }

// rideLinks are the links of the mob's riders, sent with it.
func (m *Mob) rideLinks(e *world.Entity) []protocol.EntityLink {
	seats := m.m.Seats()
	if seats == nil || len(seats.Riders()) == 0 {
		return nil
	}
	return seats.Links(e.UniqueID())
}

// mountMob seats the player on the mob, as RideableComponent's interaction: not while
// sneaking when crouching_skip_interact is set, and only as canAddPassenger allows.
func (p *Player) mountMob(o *Mob) bool {
	seats := o.m.Seats()
	if seats == nil || p.entity == nil || p.vehicle != nil || o.m.Dead() {
		return false
	}
	if seats.Rules().CrouchingSkipInteract && p.Moving(MoveSneaking) {
		return false
	}
	a := actorOf(p.entity)
	if !o.m.CanAddRider(p, a) {
		return false
	}
	if !p.mountAllowed(o) {
		// Refused, the use is over: nothing after riding in mobInteractions is tried.
		return true
	}
	if !o.m.AddRider(p, a) {
		return false
	}
	p.vehicle = o
	p.move.fall = 0
	o.entity.Send(&packet.SetActorLink{EntityLink: ride.Link(o.entity.UniqueID(), p.uniqueID, protocol.EntityLinkRider)})
	p.showSeat(true)
	return true
}

// removeRider takes a rider out of a vehicle's seats; a mob is told so it keeps its riders.
func removeRider(v vehicle, r ride.Rider) {
	if o, ok := v.(*Mob); ok {
		o.m.RemoveRider(r)
		return
	}
	v.riders().Remove(r)
}

// driveMob moves the mob the player steers where its client put it, when BDS lets the
// client predict it: a tamed, saddled horse whose controlling seat the player has, or a
// saddled nautilus the client says it predicts.
// Otherwise the player only sits. Region tick of the rider.
func (o *Mob) driveMob(p *Player, pos mgl32.Vec3, yaw float32, predicted bool) {
	camera := o.cameraDriven(p)
	if camera && p.ridePredicted != ridePredictedOf(predicted) {
		// Told once per change: whether the rider's client moves the mount itself.
		p.ridePredicted = ridePredictedOf(predicted)
		p.s.log.Info("camera mount ridden", "name", p.name, "mob", o.m.Type(), "client_predicts", predicted)
	}
	if driven := o.clientDriven(p) || predicted && camera; !driven {
		return
	}
	if !predicted {
		off := o.m.Seats().SeatOffset(p)
		pos = ride.Position(pos, yaw, off.Mul(-1))
	}
	o.m.Driven(vec(pos), yaw)
}

// clientDriven reports that p's client predicts the mob: a horse, tamed and saddled, with
// p in its controlling seat.
func (o *Mob) clientDriven(p *Player) bool {
	return horseTypes[o.m.Type()] && o.m.Flag(flagTamed) && o.m.Flag(flagSaddled) && o.controlledBy(p)
}

// ridePredictedOf is what a player's ridePredicted holds for a client that does or does not
// predict its camera mount; zero is not told yet.
func ridePredictedOf(predicted bool) int8 {
	if predicted {
		return 1
	}
	return -1
}

// cameraTypes are the mounts a rider steers by its camera (minecraft:free_camera_controlled),
// true for those that need a saddle: a nautilus in water, and a happy ghast in the air once
// its harness gives it the component.
var cameraTypes = map[string]bool{"minecraft:nautilus": true, "minecraft:zombie_nautilus": true, "minecraft:happy_ghast": false}

// cameraDriven reports a camera mount ready to steer, with p in its controlling seat: where
// p's client says it predicts the mob, the mob goes where that client put it, as a horse does.
func (o *Mob) cameraDriven(p *Player) bool {
	saddle, ok := cameraTypes[o.m.Type()]
	if !ok {
		return false
	}
	ready := o.m.Flag(state.FlagWASDFreeCameraControlled)
	if saddle {
		ready = o.m.Flag(flagSaddled)
	}
	return ready && o.controlledBy(p)
}

// Linked implements mob.RideHooks.
func (m *Mob) Linked(v *mob.Mob, rider behavior.ID, on bool) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	o, ok := m.s.entityByID(r, v.ID()).(*Mob)
	if !ok {
		return
	}
	kind := byte(protocol.EntityLinkRemove)
	if on {
		kind = riderLinkKind(v, rider)
	}
	o.entity.Send(&packet.SetActorLink{EntityLink: ride.Link(o.entity.UniqueID(), int64(rider), kind)})
}

// riderLinkKind is the link of a rider on v by its place among v's riders: the first rides,
// the others are passengers.
func riderLinkKind(v *mob.Mob, rider behavior.ID) byte {
	if seats := v.Seats(); seats != nil {
		for i, r := range seats.Riders() {
			if r.RideID() == int64(rider) {
				return ride.LinkKind(i)
			}
		}
	}
	return protocol.EntityLinkRider
}

// Landed implements mob.RideHooks: the rider lands where ExitVehicleSystem puts it.
func (m *Mob) Landed(v, rider *mob.Mob) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	o, ok := m.s.entityByID(r, v.ID()).(*Mob)
	if !ok {
		return
	}
	body := rider.RideBody()
	seat := mglVec(rider.Body().Pos)
	at := ride.Exit(rideBlocks{m.s, m.s.reg.Blocks, r}, body, o.entity.Position(), o.rideMoved(), seat, o.rideTop())
	if v.Seats() != nil && v.Seats().Rules().Dismount == ride.DismountOnTopCenter {
		pos := o.entity.Position()
		at = mgl32.Vec3{pos[0], o.rideTop() + rideExitUp, pos[2]}
	}
	rider.Teleport(vec(at))
}

// SpawnRider implements mob.RideHooks: minecraft:addrider's rider, spawned where the vehicle
// is and facing its way.
func (m *Mob) SpawnRider(v *mob.Mob, typ, event string) *mob.Mob {
	if m.entity == nil {
		return nil
	}
	r := m.entity.Region()
	if r == nil {
		return nil
	}
	method := definition.InitSpawned
	if event != "" {
		method = definition.InitEvent
	}
	o, ok := m.s.newMob(typ, mglVec(v.Body().Pos), m.entity.Rotation().Yaw, method, event)
	if !ok {
		return nil
	}
	// Its components are read now, as the spawner's mobs are, so the vehicle's seats can
	// test its families when it gets on.
	o.m.Ready(r)
	if !o.spawn(r, SpawnJockey) {
		return nil
	}
	return o.m
}

// EjectPlayer implements mob.RideHooks.
func (m *Mob) EjectPlayer(v *mob.Mob, rider behavior.ID) {
	r := m.entity.Region()
	if r == nil {
		return
	}
	o, ok := m.s.entityByID(r, v.ID()).(*Mob)
	if !ok {
		return
	}
	if p, ok := m.s.entityByID(r, rider).(*Player); ok {
		letOff(o, p)
		return
	}
	// A player no longer in the region only leaves its seat.
	for _, rr := range v.Seats().Riders() {
		if behavior.ID(rr.RideID()) == rider {
			v.RemoveRider(rr)
			break
		}
	}
}

// boostMount is a boost item used by a player riding a mob with minecraft:boostable (BDS
// 1.26.60): the mob boosts, the used stack takes the boost item's damage
// (hurtAndBreak) and, if that broke it, becomes the boost item's replace_item.
func (p *Player) boostMount(held ItemStack) bool {
	o, ok := p.vehicle.(*Mob)
	if !ok {
		return false
	}
	bi, ok := o.m.Boost(mobItem(held))
	if !ok {
		return false
	}
	inv := &p.inventory
	p.hurtHeld(bi.Damage)
	if inv.main[inv.held].Empty() && bi.ReplaceItem != "" {
		inv.main[inv.held] = p.s.freshStack(ItemStack{Name: itemName(bi.ReplaceItem), Count: 1})
		p.sendHeld()
		p.flush()
	}
	return true
}

// rideCharge is a rider's jump charge on a mob the server moves, matching BDS 1.26.60's
// riding jump: each tick the jump is held the scale grows by a tenth up to 0.9 at the ninth
// tick, then eases back towards 0.8; letting go sends the strength (the scale × 100) once
// and the scale clears 10 ticks later. Nothing charges while the mob's dash cools down.
type rideCharge struct {
	counter int32
	scale   float32
	held    bool
}

// rideChargeReset is the counter after a release: the ticks until the scale clears.
const rideChargeReset = -10

// tick runs one input tick; it returns the strength let go of, -1 for none.
func (c *rideCharge) tick(jump, cooling bool) int32 {
	if cooling {
		return -1
	}
	if jump {
		n := max(c.counter, 0)
		c.counter = n + 1
		if n <= 8 {
			c.scale = float32(n+1) * 0.1
		} else {
			c.scale = 0.8 + 0.1*2/float32(n-8)
		}
		c.held = true
		return -1
	}
	if c.held {
		c.held = false
		c.counter = rideChargeReset
		return int32(math.Floor(float64(c.scale) * 100))
	}
	if c.counter < 0 {
		c.counter++
		if c.counter == 0 {
			c.scale = 0
		}
	}
	return -1
}

// steerMob gives a mob the server moves for its rider (input_ground_controlled, not
// client-predicted: the camel) the player's input when the player has its controlling
// seat: look, stick, sprint and the jump charge. Region tick of the rider.
func (o *Mob) steerMob(p *Player, pk *packet.PlayerAuthInput) {
	steered := o.m.Flag(state.FlagWASDControlled) || o.m.Flag(state.FlagWASDFreeCameraControlled)
	if o.clientDriven(p) || !steered || !o.controlledBy(p) {
		p.rideJump = rideCharge{}
		return
	}
	strength := p.rideJump.tick(pk.InputData.Load(packet.InputFlagJumpDown), o.m.DashCooling())
	o.m.Steer(pk.Pitch, pk.Yaw, pk.MoveVector[0], pk.MoveVector[1], p.Moving(MoveSprinting), strength)
}

// controlledBy reports that p sits in the mob's controlling seat.
func (o *Mob) controlledBy(p *Player) bool {
	seats := o.m.Seats()
	if seats == nil {
		return false
	}
	all, c := seats.Riders(), seats.Rules().ControllingSeat
	return c >= 0 && c < len(all) && all[c] == ride.Rider(p)
}
