package player

import (
	"sync"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// maxQueuedInput is how many world packets a player may have waiting for
// its region's tick. A client sends one PlayerAuthInput a client tick (20
// a second), so a full queue means a client flooding the server; what
// does not fit is dropped.
const maxQueuedInput = 256

// inputQueue holds a player's world packets, in the order the client sent
// them, from its network goroutine to its region's tick. The two buffers
// are swapped, so a steady stream allocates nothing.
type inputQueue struct {
	mu      sync.Mutex
	in      []packet.Packet
	run     []packet.Packet
	dropped int
}

// push queues pk; false if the queue was full. Network goroutine.
func (q *inputQueue) push(pk packet.Packet) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.in) >= maxQueuedInput {
		q.dropped++
		return false
	}
	q.in = append(q.in, pk)
	return true
}

// take returns the queued packets and empties the queue. The slice is
// valid until the next take. Region tick.
func (q *inputQueue) take() []packet.Packet {
	q.mu.Lock()
	q.run, q.in = q.in, q.run[:0]
	q.mu.Unlock()
	return q.run
}

// think is the player's think step (world.EntityConfig.Think): it takes this tick's packets
// and runs the Setup's think steps on them, maybe on another core while other players and
// mobs think too.
func (p *Player) think(*world.Entity) {
	if p.broken.Load() {
		return
	}
	p.batch = p.input.take()
	p.thought = true
	for i := range p.s.handlers.think {
		if t := &p.s.handlers.think[i]; t.owner.Enabled() {
			callHook(&t.hook, p, p.batch, t.fn)
		}
	}
}

// Local returns the value kept on the player under key, made with newFn the first time: state
// a think step works out for the handlers of the same tick, such as an anti-cheat's movement
// simulation. It is not saved. Runs: the player's think step and its region's tick, never
// for another player's think step.
func (p *Player) Local(key any, newFn func() any) any {
	if v, ok := p.locals[key]; ok {
		return v
	}
	if p.locals == nil {
		p.locals = map[any]any{}
	}
	v := newFn()
	p.locals[key] = v
	return v
}

// handleInput runs the player's queued world packets through the frozen
// handlers, in order, on its region's tick (world.EntityConfig.Input).
func (p *Player) handleInput(*world.Entity) {
	if p.broken.Load() {
		return
	}
	defer p.guard()
	// What the last tick's scans found would stay in memory long after it left with its chunk.
	clear(p.touching[:cap(p.touching)])
	p.tickMaxes()
	p.tickEffects()
	p.tickRaidBar()
	p.tickHurt()
	p.tickHurtBy()
	p.tickBurning()
	p.tickBreath()
	p.warden.tick()
	p.tickFreeze()
	p.tickArmorVisibility()
	p.tickSpin()
	p.tickShield()
	p.tickSleep()
	p.reseat()
	if r := p.entity.Region(); r != nil {
		p.keepRideTicking(r)
		p.tickAimAssist(r)
	}
	p.brk.credits = min(p.brk.credits+1, breakCreditMax)
	p.attackCredits = min(p.attackCredits+1, attackCreditMax)
	p.placeCredits = min(p.placeCredits+1, placeCreditMax)
	p.swings = 0
	p.tickTakes()
	// The packets the think step took, so its handlers saw the same ones.
	run := p.batch
	if !p.thought {
		run = p.input.take()
	}
	p.batch, p.thought = nil, false
	for i, pk := range run {
		if h := p.s.handlers.handler(pk.ID()); h != nil {
			h(p, pk)
		}
		// A handler, vanilla's or a plugin's, must not keep the packet: the connection reads
		// the next PlayerAuthInput into this one.
		p.releasePacket(pk)
		run[i] = nil
	}
	p.runQueued()
	p.mobDebugTick()
	p.tpsLiveTick()
	p.debugTick()
	if p.entity != nil {
		p.tickPortal()
	}
	if !p.dead() {
		p.s.game.sys.GlideTick(p)
	}
	p.tickUsing()
	p.tickSpear()
	p.autoSave()
	if !p.dead() {
		p.s.game.sys.FoodTick(p)
	}
	p.tickDeathXP()
	p.tickRespawn()
	p.tickPickup()
	p.tickChest()
	p.tickDialogue()
	p.tickStation()
	p.tickUIReturn()
	p.tickUILeftovers()
	p.tickMaps()
	p.tickSpawnHold()
	p.s.checkVoid(p.entity)
	p.publishState()
}

// vanillaHandlers registers vanilla's packet handlers and systems. They go
// through the Setup like anyone else's, so each can be replaced or wrapped.
func vanillaHandlers(s *Setup) error {
	if err := Handle(s, handlePlayerAuthInput); err != nil {
		return err
	}
	if err := Handle(s, handleItemStackRequest); err != nil {
		return err
	}
	if err := Handle(s, handleMobEquipment); err != nil {
		return err
	}
	if err := Handle(s, handleBlockPick); err != nil {
		return err
	}
	if err := Handle(s, handleActorPick); err != nil {
		return err
	}
	if err := Handle(s, handleInventoryTransaction); err != nil {
		return err
	}
	if err := Handle(s, handleInteract); err != nil {
		return err
	}
	if err := Handle(s, handleContainerClose); err != nil {
		return err
	}
	if err := Handle(s, handleToggleCrafterSlot); err != nil {
		return err
	}
	if err := Handle(s, handleToggleArmorVisibility); err != nil {
		return err
	}
	if err := Handle(s, handleCommandRequest); err != nil {
		return err
	}
	if err := Handle(s, handleRequestPermissions); err != nil {
		return err
	}
	if err := Handle(s, handleRequestAbility); err != nil {
		return err
	}
	if err := Handle(s, handleBlockActorData); err != nil {
		return err
	}
	if err := Handle(s, handleLecternUpdate); err != nil {
		return err
	}
	if err := Handle(s, handleStructureBlockUpdate); err != nil {
		return err
	}
	if err := Handle(s, handleCommandBlockUpdate); err != nil {
		return err
	}
	if err := Handle(s, handleStructureTemplateRequest); err != nil {
		return err
	}
	if err := Handle(s, handleBookEdit); err != nil {
		return err
	}
	if err := Handle(s, handleMapInfoRequest); err != nil {
		return err
	}
	if err := Handle(s, handleMapCreateLockedCopy); err != nil {
		return err
	}
	if err := Handle(s, handleRespawn); err != nil {
		return err
	}
	if err := Handle(s, handlePlayerAction); err != nil {
		return err
	}
	if err := Handle(s, handleAnimate); err != nil {
		return err
	}
	if err := Handle(s, handleLevelSoundEvent); err != nil {
		return err
	}
	if err := Handle(s, handlePositionTrackingRequest); err != nil {
		return err
	}
	if err := Handle(s, handleModalFormResponse); err != nil {
		return err
	}
	if err := Handle(s, handleEmote); err != nil {
		return err
	}
	if err := Handle(s, handleNPCRequest); err != nil {
		return err
	}
	if err := Handle(s, handleAimAssist); err != nil {
		return err
	}
	if err := Handle(s, handleBossEvent); err != nil {
		return err
	}
	if err := vanillaGameplay(s); err != nil {
		return err
	}
	return s.Movement(applyMovement)
}

// handlePlayerAuthInput is vanilla's PlayerAuthInput handler: it takes the
// packet apart and hands each part to its system: block actions first,
// before movement, as BDS does, then the movement states and jump, the
// movement, and the fall and exhaustion that follow it.
func handlePlayerAuthInput(p *Player, pk *packet.PlayerAuthInput) {
	if p.portal.changing || p.moving != nil {
		// Input from before a dimension change is for the old dimension.
		return
	}
	if p.teleportWait.holds(pk.InputData.Load(packet.InputFlagHandledTeleport)) {
		// Sent before the client took the teleport: it would put the player back.
		return
	}
	if p.apartFromVehicle() {
		// On its way to the region its vehicle is in: its next input there goes on from the seat.
		return
	}
	if p.badInput(pk) {
		return
	}
	p.recordAim(pk)
	sys := p.s.game.sys
	if req, ok := pk.ItemStackRequest.Value(); ok && pk.InputData.Load(packet.InputFlagPerformItemStackRequest) {
		// The client sends some requests (the held tool's mine block action) inside its
		// input, before the block actions it goes with. They need a response like any other:
		// a client whose request is never answered keeps its slots locked and its
		// predictions unconfirmed, so stacks stop moving and the hotbar shows stale items.
		handleItemStackRequest(p, &packet.ItemStackRequest{Requests: []protocol.ItemStackRequest{req}})
	}
	if !p.dead() {
		if actions, ok := pk.BlockActions.Value(); ok {
			p.handleBlockActions(actions)
		} else {
			p.handleBlockActions(nil)
		}
		sys.MoveFlags(p, pk.InputData)
		if pk.InputData.Load(packet.InputFlagStartJumping) {
			if ev := &p.s.game.jumpEv; ev.Has() {
				ev.fire(&JumpEvent{Player: p})
			}
			sys.Jump(p)
		}
	}
	before := flatSpeed(p.move.velocity)
	p.move.velocity = pk.Delta
	p.move.forward = pk.MoveVector[1]
	if p.vehicle != nil && pk.InputData.Load(packet.InputFlagStartSneaking) {
		p.getOff()
	}
	collided := pk.InputData.Load(packet.InputFlagVerticalCollision)
	var from mgl32.Vec3
	if p.entity != nil {
		from = p.entity.Position()
	}
	pos := pk.Position
	if b, ok := p.vehicle.(*Boat); ok {
		// The driver's client predicts the boat, as in BDS; Helix takes its place as it
		// takes the player's.
		yaw := b.entity.Rotation().Yaw
		if rot, has := pk.VehicleRotation.Value(); has {
			yaw = rot[1]
		}
		// A client predicting its vehicle sends the vehicle's own position: the boat floats
		// at the y it reports (checked in game with the -debug boat trace), not a seat
		// below it.
		predicted := false
		if id, has := pk.ClientPredictedVehicle.Value(); has && id == b.entity.UniqueID() {
			predicted = true
		}
		b.drive(p, pk.Position, yaw, predicted)
	}
	if o, ok := p.vehicle.(*Mob); ok {
		yaw := o.entity.Rotation().Yaw
		if rot, has := pk.VehicleRotation.Value(); has {
			yaw = rot[1]
		}
		id, has := pk.ClientPredictedVehicle.Value()
		o.driveMob(p, pk.Position, yaw, has && id == o.entity.UniqueID())
		o.steerMob(p, pk)
	}
	if p.vehicle != nil {
		pos = p.seatPosition()
	}
	m := world.Movement{
		Pos: pos, Rot: world.Rotation{Pitch: pk.Pitch, Yaw: pk.Yaw, HeadYaw: pk.HeadYaw},
		OnGround: collided, Tick: pk.Tick,
	}
	if !p.fireMove(&m) {
		return
	}
	p.s.handlers.movement(p, m)
	if p.entity != nil {
		p.move.moved = p.entity.Position().Sub(from)
	}
	if !p.dead() {
		p.afterMove(from, collided)
		p.tickShoulders(pk.InputData.Load(packet.InputFlagStartJumping), p.move.onGround)
		if p.Gliding() && pk.InputData.Load(packet.InputFlagHorizontalCollision) && p.entity != nil {
			sys.GlideCrash(p, before, flatSpeed(p.entity.Position().Sub(from)))
		}
	}
}

// moveTo is a movement the server decides.
func moveTo(pos mgl32.Vec3, rot world.Rotation, tick uint64) world.Movement {
	return world.Movement{Pos: pos, Rot: rot, Tick: tick}
}

// applyMovement is vanilla's movement: the client's position is taken as
// it is (BDS's checks and corrections come next), and the zones follow the
// player into each new chunk.
func applyMovement(p *Player, m world.Movement) {
	p.entity.Apply(m)
	p.moveZones(m.Pos)
}

// Impossible inputs: Helix's own rule, beyond BDS. Cheat clients' "disablers" send extra inputs
// no client can make (positions that are NaN, infinite or two billion blocks away, an infinite
// move stick, tick 0) to break other servers' movement checks. Such an input is dropped whole,
// before anything in it is used.

const (
	// inputPosLimit is the farthest a position may be from 0 on any axis: past the client's own
	// world border (30 million) by a margin.
	inputPosLimit = 32_000_000
	// inputDeltaLimit is the most a client's own velocity may be per tick on any axis: faster
	// than any rocket, trident or explosion moves a player.
	inputDeltaLimit = 100
	// inputStickLimit is how far the move stick may go on either axis: keys give 1, a little
	// over for float rounding.
	inputStickLimit = 1.01
	// badInputLog is how many dropped inputs are logged per player: a disabler sends them
	// every tick.
	badInputLog = 5
)

// badInput reports whether pk is an input no client makes, and logs the first few.
func (p *Player) badInput(pk *packet.PlayerAuthInput) bool {
	why := impossibleInput(pk, p.lastInputTick)
	if why == "" {
		p.lastInputTick = max(p.lastInputTick, pk.Tick)
		return false
	}
	if p.badInputs < badInputLog {
		p.s.log.Info("impossible input dropped", "name", p.name, "why", why, "pos", pk.Position, "tick", pk.Tick)
	}
	p.badInputs++
	return true
}

// impossibleInput is why pk is impossible, or "" if it is not. last is the highest tick the
// player sent so far: once a client has counted its ticks, it never sends tick 0 again.
func impossibleInput(pk *packet.PlayerAuthInput, last uint64) string {
	switch {
	case !vecWithin(pk.Position, inputPosLimit):
		return "position"
	case !vecWithin(pk.Delta, inputDeltaLimit):
		return "velocity"
	case !finite32(pk.MoveVector[0]) || !finite32(pk.MoveVector[1]) || absf(pk.MoveVector[0]) > inputStickLimit || absf(pk.MoveVector[1]) > inputStickLimit:
		return "move stick"
	case !finite32(pk.Pitch) || !finite32(pk.Yaw) || !finite32(pk.HeadYaw):
		return "rotation"
	case !vehicleRotationReal(pk):
		return "vehicle rotation"
	case pk.Tick == 0 && last > 0:
		return "tick 0"
	}
	return ""
}

// vecWithin reports whether every axis of v is a real number no farther than limit from 0.
func vecWithin(v mgl32.Vec3, limit float32) bool {
	for _, f := range v {
		if !finite32(f) || absf(f) > limit {
			return false
		}
	}
	return true
}

// vehicleRotationReal reports whether the vehicle rotation pk carries, if any, is made of real
// numbers: a boat or mount the player steers takes its yaw as its own.
func vehicleRotationReal(pk *packet.PlayerAuthInput) bool {
	rot, ok := pk.VehicleRotation.Value()
	return !ok || finite32(rot[0]) && finite32(rot[1])
}

// InputLock is an input the server can take from a player's client. Locks add up: a set of
// them is their sum.
type InputLock uint32

// The inputs that can be locked. LockMovement stops every movement by itself, and leaves the
// other locks as they are.
const (
	LockCamera          InputLock = packet.ClientInputLockCamera
	LockMovement        InputLock = packet.ClientInputLockMovement
	LockLateralMovement InputLock = packet.ClientInputLockLateralMovement
	LockSneak           InputLock = packet.ClientInputLockSneak
	LockJump            InputLock = packet.ClientInputLockJump
	LockMount           InputLock = packet.ClientInputLockMount
	LockDismount        InputLock = packet.ClientInputLockDismount
	LockMoveForward     InputLock = packet.ClientInputLockMoveForward
	LockMoveBackward    InputLock = packet.ClientInputLockMoveBackward
	LockMoveLeft        InputLock = packet.ClientInputLockMoveLeft
	LockMoveRight       InputLock = packet.ClientInputLockMoveRight
)

// InputLocks are the inputs locked for the player. They are not saved: a player who joins again
// has none. Runs: anywhere.
func (p *Player) InputLocks() InputLock { return InputLock(p.inputLocks.Load()) }

// LockInput locks the inputs in l, or gives them back, and tells the client if that changed
// anything. Its client is what keeps to them. Runs: anywhere.
func (p *Player) LockInput(l InputLock, locked bool) {
	var before, after uint32
	if locked {
		before = p.inputLocks.Or(uint32(l))
		after = before | uint32(l)
	} else {
		before = p.inputLocks.And(^uint32(l))
		after = before &^ uint32(l)
	}
	if after != before {
		p.sendNow(&packet.UpdateClientInputLocks{Locks: after})
	}
}
