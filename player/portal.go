package player

import (
	"math"
	"math/rand/v2"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/helix/actor/vehicle"
	"github.com/helix-bedrock/helix/block/shape"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/helix/game/portal"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/mcdb"
)

// BDS 1.26.60's portal timing for players (the portal cooldown, the actor portal tick and
// the game mode's effect on it).
const (
	// playerPortalCooldown is the player's cooldown duration: standing in a portal
	// keeps the cooldown one below it, and it runs down a tick at a time outside.
	playerPortalCooldown = 10
	// portalTravelCooldown is the cooldown a trip through a nether portal leaves.
	portalTravelCooldown = 300
	// survivalPortalTime is how many ticks a survival or adventure player stands in a
	// nether portal before it takes them; creative players go at once.
	survivalPortalTime = 80
	// portalTimeDecay is how fast the time in a portal falls once out of it.
	portalTimeDecay = 4
	// netherScale is how much smaller the Nether is than the overworld.
	netherScale = 8
	// worldLimit is the furthest x or z a portal trip lands at.
	worldLimit = 32_000_000
	// arrivalWaitTicks is how long an arrival waits for the chunks around it before it
	// builds or finds the portal with what is loaded.
	arrivalWaitTicks = 200
	// dimensionTrace is how many packets after a dimension change -debug logs.
	dimensionTrace = 400
)

// portalState is the player's PortalCooldownDurationComponent and its arrival.
type portalState struct {
	cooldown, time int32
	// arrival runs on the player's region each tick after a trip until it reports
	// done; waited counts its ticks.
	arrival func(r *world.Region) bool
	waited  int
	// back is where the player set out, saved as its place until it has arrived; its dim is nil
	// after a respawn, which does not go back.
	back tripStart
	// loadingScreen numbers the ChangeDimension loading screens.
	loadingScreen uint32
	// changing is set from ChangeDimension until the client says the change is done:
	// its movement until then is from before the change. changingTicks bounds it.
	changing      bool
	changingTicks int
	rng           *rand.Rand
	// from is the dimension the last change left, for its DimensionChangeEvent.
	from *world.Dimension
}

// tripStart is where a player was when it left a dimension.
type tripStart struct {
	dim *world.Dimension
	lastPlace
}

// dimMove is a move to another dimension waiting for the old region to take the
// entity out.
type dimMove struct {
	to     *world.Dimension
	eyes   mgl32.Vec3
	rot    world.Rotation
	arrive func(r *world.Region) bool
	// respawn marks a move made by respawning, not a portal.
	respawn bool
}

// dimension is the open dimension with BDS's number id, nil if it is not open.
func (s *Host) dimension(id mcdb.Dimension) *world.Dimension {
	switch id {
	case mcdb.Overworld:
		return s.overworld
	case mcdb.Nether:
		return s.nether
	case mcdb.End:
		return s.end
	}
	return nil
}

// shapes answers which boxes blocks have for what moves in this world.
func (s *Host) shapes() shape.Shapes { return shape.Shapes{Blocks: s.reg.Blocks, End: s.end} }

// vehicles is what carts and boats ask about the blocks of this world.
func (s *Host) vehicles() vehicle.World {
	return vehicle.World{Shapes: s.shapes(), Attach: s.attach}
}

// dimensionID is BDS's number of an open dimension.
func (s *Host) dimensionID(d *world.Dimension) int32 {
	switch {
	case d != nil && d == s.nether:
		return int32(mcdb.Nether)
	case d != nil && d == s.end:
		return int32(mcdb.End)
	}
	return int32(mcdb.Overworld)
}

// maxPortalTime is the ticks the player stands in a nether portal before it goes.
func (p *Player) maxPortalTime() int32 {
	if p.creative() {
		return 0
	}
	return survivalPortalTime
}

// tickPortal is the player's part of BDS's actor portal tick and the portal blocks'
// entityInside: the time in a nether portal, the cooldown, and the trips. It runs on
// the player's region each tick.
func (p *Player) tickPortal() {
	st := &p.portal
	if st.changing {
		if st.changingTicks++; st.changingTicks > arrivalWaitTicks {
			st.changing = false
		}
	}
	if st.arrival != nil {
		if r := p.entity.Region(); r != nil {
			st.waited++
			if st.arrival(r) {
				st.arrival, st.waited = nil, 0
				p.finishArrival()
			}
		}
		return
	}
	if p.s.portals == nil || !p.initialised.Load() || p.dead() || p.moving != nil || p.vehicle != nil || p.spectating() {
		return
	}
	r := p.entity.Region()
	if r == nil {
		return
	}
	inNether, inEnd := p.portalBlocks(r)
	if inEnd && st.cooldown == 0 {
		p.enterEndPortal()
		st.cooldown = playerPortalCooldown
		return
	}
	if !inNether {
		st.time = max(st.time-portalTimeDecay, 0)
		if st.cooldown > 0 {
			st.cooldown--
		}
		return
	}
	if st.cooldown > 0 {
		st.cooldown = playerPortalCooldown - 1
		return
	}
	old := st.time
	st.time++
	if limit := p.maxPortalTime(); old >= limit {
		st.time, st.cooldown = limit, portalTravelCooldown
		p.enterNetherPortal()
	}
}

// portalBlocks reports whether the player's box is in a nether portal or end portal
// block.
func (p *Player) portalBlocks(r *world.Region) (nether, end bool) {
	feet := p.entity.Position().Sub(mgl32.Vec3{0, posHeight, 0})
	lo := world.BlockAt(feet.Sub(mgl32.Vec3{playerWidth / 2, 0, playerWidth / 2}))
	hi := world.BlockAt(feet.Add(mgl32.Vec3{playerWidth / 2, playerHeight, playerWidth / 2}))
	for x := lo[0]; x <= hi[0]; x++ {
		for y := lo[1]; y <= hi[1]; y++ {
			for z := lo[2]; z <= hi[2]; z++ {
				b, ok := r.Block(cube.Pos{x, y, z}, 0)
				if !ok {
					continue
				}
				nether = nether || p.s.portals.IsPortal(b)
				end = end || p.s.portals.IsEndPortal(b)
			}
		}
	}
	return nether, end
}

// enterNetherPortal sends the player through a nether portal: from the overworld to
// the Nether, from anywhere else to the overworld, at the position BDS's dimensions
// translate (x and z divided or multiplied by 8, y kept, within 32 million), then to
// the nearest portal there within 128 blocks or a new one.
func (p *Player) enterNetherPortal() {
	from := p.s.dimensionID(p.dim)
	to := mcdb.Nether
	if from != int32(mcdb.Overworld) {
		to = mcdb.Overworld
	}
	dest := p.s.dimension(to)
	if dest == nil || !p.portalAllowed(PortalNether, dest) {
		return
	}
	eyes := p.entity.Position()
	feet := eyes.Sub(mgl32.Vec3{0, posHeight, 0})
	origin := p.s.portals.Origin(mcdb.Dimension(from), world.BlockAt(feet), feet)
	target, _ := dimensionPos(mcdb.Dimension(from), to, feet)
	target[0], target[2] = clampWorld(target[0]), clampWorld(target[2])
	rg := dest.Range()
	target[1] = min(max(target[1], float32(rg[0])), float32(rg[1]))
	p.changeDimension(&dimMove{to: dest, eyes: target.Add(mgl32.Vec3{0, posHeight, 0}), rot: p.entity.Rotation(), arrive: func(r *world.Region) bool {
		return p.arriveAtPortal(r, to, target, origin)
	}})
}

// dimensionPos is where feet in dimension from is in dimension to: an eighth of it going
// into the Nether, eight times it coming out, the arrival platform in the End. It reports
// false from the End to the Nether, which nothing joins.
func dimensionPos(from, to mcdb.Dimension, feet mgl32.Vec3) (mgl32.Vec3, bool) {
	switch {
	case from == to:
		return feet, true
	case to == mcdb.End:
		at := portal.EndArrival
		return mgl32.Vec3{float32(at[0]), float32(at[1]), float32(at[2])}, true
	case from == mcdb.End && to == mcdb.Nether:
		return mgl32.Vec3{}, false
	case to == mcdb.Nether:
		return mgl32.Vec3{feet[0] / netherScale, feet[1], feet[2] / netherScale}, true
	case from == mcdb.Nether:
		return mgl32.Vec3{feet[0] * netherScale, feet[1], feet[2] * netherScale}, true
	}
	return feet, true
}

// clampWorld keeps a portal trip's x or z within BDS's limit, whole as BDS makes it.
func clampWorld(v float32) float32 {
	return float32(min(max(math.Trunc(float64(v)), -worldLimit), worldLimit))
}

// arriveAtPortal is what BDS does at the end of a nether portal trip, once
// the chunks around the target are loaded (or the wait ran out): the nearest recorded
// portal, else a new one. It turns with a portal that faces another way.
func (p *Player) arriveAtPortal(r *world.Region, dim mcdb.Dimension, target mgl32.Vec3, origin portal.Origin) bool {
	at := world.BlockAt(target)
	if !p.areaLoaded(r, at) && p.portal.waited < arrivalWaitTicks {
		return false
	}
	a, ok := p.s.portals.Find(r, dim, at, origin)
	if !ok {
		a = p.s.portals.Make(r, dim, target, origin, p.portalRand())
	}
	p.teleportFeet(a.Pos, turned(p.entity.Rotation(), a.Turn))
	return true
}

// turned is rot turned to the right by degrees.
func turned(rot world.Rotation, degrees float32) world.Rotation {
	if degrees != 0 {
		rot.Yaw, rot.HeadYaw = direction.WrapDegrees(rot.Yaw+degrees), direction.WrapDegrees(rot.HeadYaw+degrees)
	}
	return rot
}

// areaLoaded reports whether the chunks within 16 blocks of at are loaded in r.
func (p *Player) areaLoaded(r *world.Region, at cube.Pos) bool { return portalAreaLoaded(r, at) }

// portalRand is the player's random source for building portals.
func (p *Player) portalRand() *rand.Rand {
	if p.portal.rng == nil {
		p.portal.rng = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())) //nolint:gosec // gameplay randomness
	}
	return p.portal.rng
}

// enterEndPortal sends the player through an end portal: into the End
// onto its arrival platform, or out of the End to its respawn point in the overworld.
// BDS shows the credits on the way out; Helix does not yet.
func (p *Player) enterEndPortal() {
	if p.dim == p.s.end {
		if to := p.respawnDimension(); to == nil || !p.portalAllowed(PortalEnd, to) {
			return
		}
		p.leaveEnd()
		return
	}
	if p.s.end == nil || !p.portalAllowed(PortalEnd, p.s.end) {
		return
	}
	arrival := portal.EndArrival
	feet, _ := dimensionPos(mcdb.Overworld, mcdb.End, mgl32.Vec3{})
	rot := p.entity.Rotation()
	rot.Pitch = 0
	p.changeDimension(&dimMove{to: p.s.end, eyes: feet.Add(mgl32.Vec3{0, posHeight, 0}), rot: rot, arrive: func(r *world.Region) bool {
		if !p.areaLoaded(r, arrival) && p.portal.waited < arrivalWaitTicks {
			return false
		}
		p.s.portals.EndPlatform(r)
		p.teleportFeet(feet, rot)
		return true
	}})
}

// leaveEnd sends the player out of the End to its respawn point: it lands at the bed (or
// world spawn), and once the bed's chunk is loaded it moves to the spot beside the bed BDS's
// respawn picks. A forced point is gone to in its own dimension, even back in the End.
func (p *Player) leaveEnd() {
	if p.spawn.forced() && p.respawnDimension() == p.dim {
		p.teleportFeet(p.forcedFeet(p.entity.Region(), false), p.entity.Rotation())
		return
	}
	p.toSpawn(false)
}

// forcedFeet is where the player's feet go at its forced point in r. As measured on BDS, leaving
// the End by its portal puts them on the block's corner, a respawn in its middle.
func (p *Player) forcedFeet(r *world.Region, respawn bool) mgl32.Vec3 {
	feet := p.forcedRespawn(r).Sub(mgl32.Vec3{0, posHeight, 0})
	if !respawn {
		feet[0], feet[2] = feet[0]-0.5, feet[2]-0.5
	}
	return feet
}

// toForcedPoint moves the player to its forced respawn point in another dimension.
func (p *Player) toForcedPoint(to *world.Dimension, respawn bool) {
	point := p.spawn.stand
	p.changeDimension(&dimMove{to: to, eyes: p.forcedEyes(), rot: p.entity.Rotation(), respawn: respawn, arrive: func(r *world.Region) bool {
		if !p.areaLoaded(r, point) && p.portal.waited < arrivalWaitTicks {
			return false
		}
		if p.spawn.forced() {
			p.teleportFeet(p.forcedFeet(r, respawn), p.entity.Rotation())
		}
		return true
	}})
}

// toSpawn moves the player to its respawn point in another dimension, by a respawn or a portal:
// its forced point, else its bed or the world's spawn in the overworld.
func (p *Player) toSpawn(respawn bool) {
	if p.spawn.forced() {
		p.toForcedPoint(p.respawnDimension(), respawn)
		return
	}
	spawn, _ := p.worldSpawn()
	bedSpawn := p.spawn.set && p.spawn.dim == spawnOverworld
	if bedSpawn {
		bed := p.spawn.pos
		spawn = mgl32.Vec3{float32(bed[0]) + 0.5, float32(bed[1]) + 1 + posHeight, float32(bed[2]) + 0.5}
	}
	p.changeDimension(&dimMove{to: p.s.overworld, eyes: spawn, rot: p.entity.Rotation(), respawn: respawn, arrive: func(r *world.Region) bool {
		if !bedSpawn {
			if respawn {
				p.teleportFeet(p.worldRespawn(r).Sub(mgl32.Vec3{0, posHeight, 0}), p.entity.Rotation())
			}
			return true
		}
		if !p.areaLoaded(r, p.spawn.pos) && p.portal.waited < arrivalWaitTicks {
			return false
		}
		if at, ok := p.bedRespawn(r); ok {
			p.teleportFeet(at.Sub(mgl32.Vec3{0, posHeight, 0}), p.entity.Rotation())
		}
		return true
	}})
}

// changeDimension starts a move to another dimension: the region takes the entity
// out on its next tick, then arrive puts it in the new dimension. Region tick.
func (p *Player) changeDimension(mv *dimMove) {
	if p.moving != nil || p.entity == nil || mv.to == nil || mv.to == p.dim {
		return
	}
	p.moving = mv
	p.entity.Remove()
}

// arrive puts the player in the dimension of its move, as BDS 1.26.60's
// PlayerDimensionTransferer does: ChangeDimension with a new loading screen,
// then the chunks of the new dimension around it; the dimension change
// done action follows once the player is placed there (see
// finishArrival). BDS sends PlayStatus PlayerSpawn only on the first spawn,
// never on a dimension change. Right after ChangeDimension it removes from the client the
// entities it was shown in the old dimension, as BDS does. It runs on the old region when it took
// the entity out. It does nothing and reports false when the player leaves the server.
func (p *Player) arrive(mv *dimMove) bool {
	z := &p.zone
	z.mu.Lock()
	if p.leaving {
		z.mu.Unlock()
		return false
	}
	old, was := p.viewer, p.entity
	switch {
	case mv.respawn:
		p.portal.back = tripStart{}
	case p.portal.arrival == nil || p.portal.back.dim == nil:
		p.portal.back = tripStart{p.dim, lastPlace{was.Position(), was.Rotation()}}
	}
	p.portal.from, p.dim = p.dim, mv.to
	p.viewer = p.addViewer(mv.to)
	z.pos, z.published = mv.eyes, false
	p.entity = mv.to.NewEntity(p.entityConfig(mv.eyes, mv.rot))
	p.entity.SetTags(was.Tags())
	z.mu.Unlock()
	old.Close()
	// BDS names the dimensions before it sends the change.
	p.send(&packet.Event{EntityRuntimeID: p.entity.UniqueID(), UsePlayerID: true, Event: &protocol.PortalUsedEvent{
		FromDimensionID: p.s.dimensionID(p.portal.from), ToDimensionID: p.s.dimensionID(mv.to),
	}})
	p.portal.loadingScreen++
	p.traceSends.Store(dimensionTrace)
	p.send(&packet.ChangeDimension{Dimension: p.s.dimensionID(mv.to), Position: mv.eyes, Respawn: mv.respawn, LoadingScreenID: protocol.Option(p.portal.loadingScreen)})
	for _, id := range was.Forgotten() {
		p.send(&packet.RemoveActor{EntityUniqueID: id})
	}
	p.portal.arrival, p.portal.waited = mv.arrive, 0
	p.portal.changing, p.portal.changingTicks = true, 0
	p.move = moveState{}
	mv.to.Add(p.entity)
	p.moveZones(mv.eyes)
	p.flush()
	return true
}

// finishArrival tells the client the dimension change is done, once the player is
// placed in the new dimension, as BDS sends PlayerAction 14 last when it transfers a player.
func (p *Player) finishArrival() {
	p.send(&packet.PlayerAction{EntityRuntimeID: p.runtimeID, ActionType: protocol.PlayerActionDimensionChangeDone})
	p.flush()
	if ev := &p.s.game.dimensionEv; ev.Has() {
		ev.fire(&DimensionChangeEvent{Player: p, From: p.portal.from, To: p.dim})
	}
	p.arrivedIn()
}

// teleportFeet moves the player to feet and tells its client, as a teleport.
func (p *Player) teleportFeet(feet mgl32.Vec3, rot world.Rotation) {
	p.teleportFeetCause(feet, rot, packet.TeleportCauseUnknown)
}

// teleportFeetCause is teleportFeet telling the client the teleport's cause.
func (p *Player) teleportFeetCause(feet mgl32.Vec3, rot world.Rotation, cause int32) {
	eyes := feet.Add(mgl32.Vec3{0, posHeight, 0})
	if !p.entity.Apply(world.Movement{Pos: eyes, Rot: rot, Tick: p.entity.Tick()}) {
		return
	}
	p.move.fall = 0
	if w := &p.move.wind; w.step(windFlightEnd{from: w.start, to: w.start, moved: true}) {
		p.awardAchievement(protocol.AchievementWhoNeedsRockets)
	}
	p.moveZones(eyes)
	p.send(&packet.MovePlayer{
		EntityRuntimeID: p.runtimeID, Position: eyes, Pitch: rot.Pitch, Yaw: rot.Yaw, HeadYaw: rot.HeadYaw,
		Mode: packet.MoveModeTeleport, Tick: p.entity.Tick(),
		// A teleport always carries its cause: the client rejects one
		// without and disconnects with BadPacket. BDS's dimension transfer builds it with
		// cause and source 0 (into).
		TeleportData: protocol.Option(protocol.TeleportData{TeleportCause: cause}),
	})
	p.flush()
}

// lightPortal is flint and steel's portal lighting (BDS tries it before setting fire):
// true if the fire at pos made a
// portal instead.
func (p *Player) lightPortal(r *world.Region, pos cube.Pos) bool {
	if p.s.portals == nil {
		return false
	}
	return p.s.portals.Light(r, mcdb.Dimension(p.s.dimensionID(r.Dimension())), pos)
}

// useEnderEye puts an eye of ender into the end portal frame at pos, if it has none:
// the frame fills (sound), the eye is used up outside creative, and a finished ring
// opens the end portal (sound). It reports whether the eye went in.
func (p *Player) useEnderEye(r *world.Region, pos cube.Pos) bool {
	if p.s.portals == nil {
		return false
	}
	b, ok := r.Block(pos, 0)
	if !ok {
		return false
	}
	frame, eye := p.s.portals.IsFrame(b)
	if !frame || eye {
		return false
	}
	filled, ok := p.s.portals.WithEye(b)
	if !ok || !r.SetBlock(pos, 0, filled) {
		return false
	}
	r.UpdateNeighbours(pos)
	playSound(r, pos, soundEvent{name: packet.SoundEventEnderEyePlaced, pos: blockCenter(pos), extra: -1}, nil)
	p.useUpHeld()
	p.thrownAt = r.CurrentTick()
	if mid, opened := p.s.portals.OpenEndPortal(r, pos); opened {
		playSound(r, mid, soundEvent{name: packet.SoundEventEndPortalCreated, pos: blockCenter(mid), extra: -1}, nil)
	}
	return true
}

// arrivedIn runs once the player is placed in its dimension, by joining or by any
// dimension change (a portal, a command, a respawn). In the End it starts the dragon fight
// the first time, as BDS's fight starts with a player in the End however they got there.
func (p *Player) arrivedIn() {
	if p.dim == p.s.end && p.s.end != nil && p.s.onEnterEnd != nil {
		p.s.onEnterEnd()
	}
}

// PortalKind is the kind of portal a player goes through.
type PortalKind int

// The portal kinds.
const (
	PortalNether PortalKind = iota
	PortalEnd
)

// PortalEvent fires when a player is about to go through a portal, before it leaves its
// dimension. Cancelled, it stays, and tries again once the portal's cooldown is over if it
// still stands in it. Runs: the player's region.
type PortalEvent struct {
	Cancellable
	Player *Player
	Portal PortalKind
	// To is the dimension it goes to.
	To *world.Dimension
}

// OnPortal listens to players going through portals.
func OnPortal(s *Setup, fn func(e *PortalEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.portalEv, fn, p, opts...)
}

// portalAllowed fires the PortalEvent of a trip through portal to the dimension to; false if a
// listener cancelled it or moved the player itself.
func (p *Player) portalAllowed(portal PortalKind, to *world.Dimension) bool {
	ev := &p.s.game.portalEv
	if !ev.Has() {
		return true
	}
	e := PortalEvent{Player: p, Portal: portal, To: to}
	ev.fire(&e)
	return !e.Cancelled() && p.entity != nil && p.moving == nil
}

// DimensionChangeEvent fires when a player arrived in another dimension, by a portal, a
// teleport or a respawn, once it is placed there. Runs: the player's region.
type DimensionChangeEvent struct {
	Player *Player
	// From is the dimension it left, To the one it is in.
	From, To *world.Dimension
}

// OnDimensionChange listens to players arriving in other dimensions.
func OnDimensionChange(s *Setup, fn func(e *DimensionChangeEvent), p Priority, opts ...ListenOption) error {
	return addListener(s, &s.h.game.dimensionEv, fn, p, opts...)
}

// Dimension is the open dimension with BDS's number id, nil if it is not open: the overworld,
// the Nether or the End. Runs: anywhere.
func (s *Host) Dimension(id mcdb.Dimension) *world.Dimension { return s.dimension(id) }
