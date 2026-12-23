package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/path"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/world"
)

// The ender dragon's own half, as BDS 1.26.70 runs it: the node graph and path search its
// goals fly by, its flight toward the goals' fly target, its head and wings hitting what they
// touch, the blocks it flies through, the end crystals that heal it and the damage it takes.
// Its goals live in the entity library (behavior.Dragon*); they reach this half through the
// dragon view below.

// The dragon's node graph: dragonNodes nodes on three rings around the origin.
const (
	dragonNodes = 24
	// dragonOuter, dragonMiddle and dragonInner are the first node of each ring.
	dragonOuter, dragonMiddle, dragonInner = 0, 12, 20
	// The rings' radii and the height each is raised above the ground.
	dragonOuterRadius, dragonMiddleRadius, dragonInnerRadius = 60, 40, 20
	dragonOuterRise, dragonMiddleRise, dragonInnerRise       = 5, 15, 5
	// dragonNodeTop is the highest a node goes; dragonNodeFloor is how far above sea level
	// the lowest node goes.
	dragonNodeTop   = 128
	dragonNodeFloor = 10
)

// dragonLinks are the nodes each node links to, as bit masks over the node indices.
var dragonLinks = [dragonNodes]uint32{
	6146, 8197, 8202, 16404, 32808, 32848, 65696, 131392, 131712, 263424, 526848, 525313,
	1581057, 3166214, 2138120, 6373424, 4358208, 12910976, 9044480, 9706496,
	15216640, 13688832, 11763712, 8257536,
}

// The dragon's flight numbers.
const (
	// dragonTurnSpeed is the turn speed it starts with.
	dragonTurnSpeed = 0.7
	// dragonClimb is how much of the climb ratio goes into the vertical speed each tick.
	dragonClimb = 0.1
	// dragonMaxTurn is the most yaw error, in degrees, it turns by.
	dragonMaxTurn = 50
	// dragonTurnCap caps the speed the turn rate is divided by; dragonYawDamp keeps that
	// much of the yaw speed each tick and dragonYawStep is how much of it turns the yaw.
	dragonTurnCap = 40
	dragonYawDamp = 0.8
	dragonYawStep = 0.1
	// dragonThrust is the push forward each tick; dragonWallSlow slows the move in a wall.
	dragonThrust   = 0.06
	dragonWallSlow = 0.8
	// dragonDragBase and dragonDragAlign make the horizontal drag; dragonDragY the vertical.
	dragonDragBase  = 0.875
	dragonDragAlign = 0.075
	dragonDragY     = 0.91
	// dragonLatency is how many past ticks of yaw and height it keeps for its parts.
	dragonLatency = 64
	// dragonDeathTicks is how long its death lasts.
	dragonDeathTicks = 200
	// dragonDeathSoundAt is the death tick its death sound plays on.
	dragonDeathSoundAt = 2
	// soundDeath is the death level sound.
	soundDeath = 14
)

// The dragon's own sounds: its growl now and then while it flies, and a flap each wing beat.
const (
	// dragonGrowlFirst is the growl timer it starts with; dragonGrowlMin and
	// dragonGrowlSpread make the wait after each growl, in ticks.
	dragonGrowlFirst  = 100
	dragonGrowlMin    = 200
	dragonGrowlSpread = 200
	// dragonFlapAt is the wing beat's cosine the flap sound plays as it rises through.
	dragonFlapAt = -0.3
	// dragonFlapSit is the wing beat's step each tick while it sits; dragonFlapFly scales
	// its step in flight.
	dragonFlapSit = 0.1
	dragonFlapFly = 0.2
	// soundFlap is the flap level sound.
	soundFlap = 28
)

// The dragon's parts it hits with: offsets ahead of the body and sizes.
const (
	dragonHeadAhead = 6.5
	dragonNeckAhead = 5.5
	dragonHeadSize  = 1
	dragonNeckSize  = 3
	dragonWingSide  = 4.5
	dragonWingRise  = 2
	dragonWingW     = 4
	dragonWingH     = 3
	// dragonHeadSitDrop is the head's height offset while it sits; dragonSitPitch the
	// head's pitch then.
	dragonHeadSitDrop = -1
	dragonSitPitch    = -45
	// dragonPitchScale turns the height change of the last ticks into the neck's pitch.
	dragonPitchScale = 10
	// The latency records the neck pitch and head height read.
	dragonPitchFrom, dragonPitchTo = 5, 10
	dragonHeadFrom                 = 5
)

// The dragon's hits.
const (
	// dragonWingGrowX/Y and dragonWingDrop grow a wing's box into the box it knocks back.
	dragonWingGrowX, dragonWingGrowY = 4, 2
	dragonWingDrop                   = 2
	dragonWingPush                   = 4
	dragonWingLift                   = 0.2
	dragonWingMinSq                  = 0.1
	dragonWingDamage                 = 5
	// dragonHeadGrow grows the head and neck boxes into the box they bite in.
	dragonHeadGrow   = 1
	dragonHeadDamage = 10
	// dragonBreakEvent is the level event played where it broke blocks.
	dragonBreakEvent = 2009
)

// The end crystals that heal the dragon.
const (
	// dragonCrystalChance is the 1 in n chance each tick to look for a crystal.
	dragonCrystalChance = 10
	// dragonCrystalReach grows its box into the box it looks in; dragonCrystalSq is the
	// squared distance a crystal must be nearer than.
	dragonCrystalReach = 32
	dragonCrystalSq    = 1024
	// dragonHealEvery is how often a crystal heals it by one.
	dragonHealEvery = 10
	// dragonCrystalHit is the damage it takes when the crystal healing it is destroyed.
	dragonCrystalHit = 10
	// dragonCountEvery is how often the crystals still standing are counted.
	dragonCountEvery = 100
	// dragonPillarReach is how far from the origin the pillars' crystals are counted.
	dragonPillarReach = 48
)

// The damage the dragon takes.
const (
	// dragonMinDamage is the least damage it notices.
	dragonMinDamage = 0.01
	// dragonSitShare is the share of its health that, taken while it sits, sends it off.
	dragonSitShare = 0.25
)

// The damage causes the dragon tells apart, as BDS numbers them (entity attack and
// projectile are shared with the other mobs).
const (
	causeSuffocation = 4
	causeBlockBlast  = 10
	// causeSelfDestruct is /kill's damage: it takes the dragon's health to 0 whatever the
	// filter says, as BDS's kill does, so its death plays where it is.
	causeSelfDestruct = 13
)

// Crystal is an end crystal as the dragon sees it.
type Crystal struct {
	ID  behavior.ID
	Pos behavior.Vec3
}

// DragonHooks is what an engine that runs the ender dragon implements on its Hooks.
type DragonHooks interface {
	// EndCrystals appends the end crystals in r whose boxes touch b. It only reads: it runs
	// while mobs think.
	EndCrystals(r *world.Region, dst []Crystal, b behavior.Box) []Crystal
	// PushEntity adds v to the velocity of the player or mob id. Runs: Apply.
	PushEntity(m *Mob, id behavior.ID, v behavior.Vec3)
	// SpawnDragonBreath leaves the dragon's breath cloud at p. Runs: Apply.
	SpawnDragonBreath(m *Mob, p behavior.Vec3, radius float32, duration int32)
}

// dragonState is an ender dragon's own state.
type dragonState struct {
	// target is the point it flies to; zero is none.
	target behavior.Vec3
	// crystals is how many end crystals still stand on the pillars.
	crystals int32
	// flames is how many times it breathed fire since it last landed.
	flames int32
	// turnSpeed is how fast it turns toward the target; yawSpeed is its turn of the tick.
	turnSpeed, yawSpeed float32
	// nodes is its node graph. built is set once it is built and loaded once it was built
	// with every chunk within dragonOuterRadius of the origin loaded; until then it is built
	// again each time it is used, so no node keeps the height of ground that was missing.
	nodes         [dragonNodes]behavior.Pos
	built, loaded bool
	// heal is the end crystal healing it, healAt where it stands.
	heal   behavior.ID
	healAt behavior.Vec3
	// sitDamage is the damage taken since it sat down.
	sitDamage float32
	// inWall is set when its head, neck or body is in blocks it could not break.
	inWall bool
	// lat holds the yaw and height of the last dragonLatency ticks; latAt is the newest.
	lat   [dragonLatency][2]float32
	latAt int
	// dying is set once its death started.
	dying bool
	// flap is the wing beat, one per whole number; oldFlap is last tick's.
	flap, oldFlap float32
	// growl counts down the ticks to its next growl.
	growl int32
	// crystalBuf is scratch for the crystal searches.
	crystalBuf []Crystal
	// hitBuf is scratch for the hit searches.
	hitBuf []behavior.Actor
}

// isDragon reports an ender dragon.
func (m *Mob) isDragon() bool { return m.drag != nil }

// dragonInit gives an ender dragon its state.
func (m *Mob) dragonInit() {
	if m.typ != entityname.EnderDragon || m.drag != nil {
		return
	}
	m.drag = &dragonState{turnSpeed: dragonTurnSpeed, heal: behavior.NoID, latAt: -1, growl: dragonGrowlFirst}
}

// DragonDying reports an ender dragon whose death has started: it keeps 1 health while it
// flies to the podium and rises, and its boss bar shows none.
func (m *Mob) DragonDying() bool { return m.drag != nil && m.drag.dying }

// DragonPodiumDeath reports an ender dragon killed in a fight that reached the podium and
// dies there, not one that /kill took to 0 health on the spot.
func (m *Mob) DragonPodiumDeath() bool {
	return m.DragonDying() && m.Dead() && m.lastCause != causeSelfDestruct
}

// DeathTime is how many ticks the mob has been dead: 0 while alive. The dragon's death runs
// until dragonDeathTicks.
func (m *Mob) DeathTime() int32 { return m.deathTime }

// goalSelf is the mob as its goals see it: an ender dragon's goals need its dragon view.
func (m *Mob) goalSelf() behavior.Mob {
	if m.isDragon() {
		return dragonView{m}
	}
	return m
}

// dragonView is an ender dragon as its goals see it (behavior.Dragon).
type dragonView struct{ *Mob }

var _ behavior.Dragon = dragonView{}

// FlyTarget implements behavior.Dragon.
func (d dragonView) FlyTarget() behavior.Vec3 { return d.drag.target }

// SetFlyTarget implements behavior.Dragon.
func (d dragonView) SetFlyTarget(p behavior.Vec3) { d.drag.target = p }

// CrystalsAlive implements behavior.Dragon.
func (d dragonView) CrystalsAlive() int32 { return d.drag.crystals }

// FlameCount implements behavior.Dragon.
func (d dragonView) FlameCount() int32 { return d.drag.flames }

// SetFlameCount implements behavior.Dragon.
func (d dragonView) SetFlameCount(n int32) { d.drag.flames = n }

// SetSitting implements behavior.Dragon: it sets the sitting flag and stops the dragon.
func (d dragonView) SetSitting(on bool) {
	d.SetFlag(behavior.FlagSitting, on)
	d.body.Vel = behavior.Vec3{}
	if on {
		d.drag.sitDamage = 0
	}
}

// Nodes implements behavior.Dragon.
func (d dragonView) Nodes() []behavior.Pos {
	d.dragonNodes()
	return d.drag.nodes[:]
}

// ClosestNode implements behavior.Dragon.
func (d dragonView) ClosestNode() int {
	p := d.body.Pos
	return d.closestNode(floor32(p.X), floor32(p.Y), floor32(p.Z))
}

// DragonPath implements behavior.Dragon.
func (d dragonView) DragonPath(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool) []behavior.Pos {
	return d.dragonPath(dst, from, to, final, hasFinal)
}

// SetAirSpeed implements behavior.Dragon.
func (d dragonView) SetAirSpeed(v float32) { d.body.AirSpeed = v }

// SetTurnSpeed implements behavior.Dragon.
func (d dragonView) SetTurnSpeed(v float32) { d.drag.turnSpeed = v }

// HeadLook implements behavior.Dragon: the view along the yaw and pitch, and looking up by
// dragonSitPitch while it sits.
func (d dragonView) HeadLook(float32) behavior.Vec3 {
	pitch := d.pitch
	if d.Flag(behavior.FlagSitting) {
		pitch = dragonSitPitch
	}
	yaw, p := float64(d.yaw)*degToRad, float64(pitch)*degToRad
	return behavior.Vec3{
		X: float32(-math.Sin(yaw) * math.Cos(p)),
		Y: float32(-math.Sin(p)),
		Z: float32(math.Cos(yaw) * math.Cos(p)),
	}
}

// HeadBox implements behavior.Dragon.
func (d dragonView) HeadBox() behavior.Box { return d.dragonPart(dragonHeadAhead, dragonHeadSize) }

// YawSpeed implements behavior.Dragon.
func (d dragonView) YawSpeed() float32 { return d.drag.yawSpeed }

// SetYawSpeed implements behavior.Dragon.
func (d dragonView) SetYawSpeed(v float32) { d.drag.yawSpeed = v }

// StartLanding implements behavior.Dragon.
func (d dragonView) StartLanding() { d.fire(onStartLanding, nil) }

// StartTakeoff implements behavior.Dragon.
func (d dragonView) StartTakeoff() { d.fire(onStartTakeoff, nil) }

// Health implements behavior.Dragon: the exact health.
func (d dragonView) Health() float32 { return d.hp.Value() }

// ShootFireball implements behavior.Dragon: its shooter's projectile at t.
func (d dragonView) ShootFireball(t behavior.Actor) {
	if t == nil || d.states == nil || d.states.Shooter == nil {
		return
	}
	cfg := d.states.Shooter
	var rnd behavior.Random
	if d.v.rnd != nil {
		rnd = d.v.rnd
	}
	def, aux, _ := cfg.Pick(&d.stateEnv, t, rnd)
	if def == "" {
		return
	}
	d.do(op{kind: opShoot, id: t.ID(), name: def, n: aux, amount: cfg.Power, other: behavior.ID(cfg.Sound)})
}

// SpawnBreath implements behavior.Dragon: the cloud spawns at Apply.
func (d dragonView) SpawnBreath(p behavior.Vec3, radius float32, duration int32, _ string) {
	d.do(op{kind: opDragonBreath, at: p, amount: radius, n: duration})
}

// Particle implements behavior.Dragon. BDS's server sends nothing for the particles of the
// flight to the podium, so neither does Helix.
func (dragonView) Particle(int32, behavior.Vec3) {}

// The trigger components the dragon fires when it lands and takes off.
const (
	onStartLanding = "minecraft:on_start_landing"
	onStartTakeoff = "minecraft:on_start_takeoff"
)

// degToRad turns degrees into radians.
const degToRad = math.Pi / 180

// dragonNodes builds the node graph, and builds it again once the ground under every node is
// loaded.
func (m *Mob) dragonNodes() {
	d := m.drag
	if d.built && d.loaded {
		return
	}
	loaded := m.dragonGroundLoaded()
	if d.built && !loaded {
		return
	}
	w := goalWorld{&m.v}
	for i := range dragonNodes {
		var a float64
		var r, rise int32
		switch {
		case i < dragonMiddle:
			a, r, rise = float64(float32(i)*0.5235988-6.2831855), dragonOuterRadius, dragonOuterRise
		case i < dragonInner:
			a, r, rise = float64(float32(i-dragonMiddle)*0.7853982-6.2831855), dragonMiddleRadius, dragonMiddleRise
		default:
			a, r, rise = float64(float32(i-dragonInner)*1.5707964-6.2831855), dragonInnerRadius, dragonInnerRise
		}
		x := int32(float32(math.Cos(a)) * float32(r))
		z := int32(float32(math.Sin(a)) * float32(r))
		y := min(int32(dragonNodeTop), max(w.AboveTopSolid(x, z)+rise, w.SeaLevel()+dragonNodeFloor))
		d.nodes[i] = behavior.Pos{X: x, Y: y, Z: z}
	}
	d.built, d.loaded = true, loaded
}

// dragonGroundLoaded reports whether every chunk within dragonOuterRadius of the world origin
// is loaded, so the ground height under every node is known.
func (m *Mob) dragonGroundLoaded() bool {
	for cx := int32(-dragonOuterRadius) >> 4; cx <= dragonOuterRadius>>4; cx++ {
		for cz := int32(-dragonOuterRadius) >> 4; cz <= dragonOuterRadius>>4; cz++ {
			if !m.v.loaded(path.Pos{X: cx << 4, Z: cz << 4}) {
				return false
			}
		}
	}
	return true
}

// dragonFirstNode is the first node the dragon may fly to: the outer ring only while
// crystals stand.
func (m *Mob) dragonFirstNode() int {
	if m.drag.crystals == 0 {
		return dragonMiddle
	}
	return dragonOuter
}

// closestNode is the node nearest (x, y, z), node 0 when none is nearer than the search.
func (m *Mob) closestNode(x, y, z int32) int {
	m.dragonNodes()
	best, most := 0, behavior.DefaultDragonFlight().NodeSearch
	for i := m.dragonFirstNode(); i < dragonNodes; i++ {
		n := m.drag.nodes[i]
		dx, dy, dz := float32(n.X-x), float32(n.Y-y), float32(n.Z-z)
		if d := dx*dx + dy*dy + dz*dz; d < most {
			best, most = i, d
		}
	}
	return best
}

// nodeDist is the distance between two nodes.
func nodeDist(a, b behavior.Pos) float32 {
	dx, dy, dz := float32(a.X-b.X), float32(a.Y-b.Y), float32(a.Z-b.Z)
	return float32(math.Sqrt(float64(dx*dx + dy*dy + dz*dz)))
}

// dragonPath is the A* search over the node graph from node from to node to, appended to
// dst and followed by final when hasFinal. When to cannot be reached it is the path to the
// node that came nearest; dst comes back unchanged when there is no path at all.
func (m *Mob) dragonPath(dst []behavior.Pos, from, to int, final behavior.Pos, hasFinal bool) []behavior.Pos {
	m.dragonNodes()
	if from < 0 || from >= dragonNodes || to < 0 || to >= dragonNodes {
		return dst
	}
	nodes := &m.drag.nodes
	var g, f [dragonNodes]float32
	var came [dragonNodes]int8
	var open, closed uint32
	for i := range came {
		came[i] = -1
	}
	end := nodes[to]
	f[from] = nodeDist(nodes[from], end)
	open = 1 << from
	closest, least := from, float32(math.MaxFloat32)
	first := m.dragonFirstNode()
	reached := false
	for open != 0 {
		n := -1
		for i := range dragonNodes {
			if open&(1<<i) != 0 && (n < 0 || f[i] < f[n]) { //nolint:gosec // n is a node index once set
				n = i
			}
		}
		open &^= 1 << n
		if n == to {
			closest, reached = n, true
			break
		}
		if d := nodeDist(nodes[n], end); d < least {
			closest, least = n, d
		}
		closed |= 1 << n
		for l := first; l < dragonNodes; l++ {
			if dragonLinks[n]&(1<<l) == 0 || closed&(1<<l) != 0 {
				continue
			}
			cost := g[n] + nodeDist(nodes[n], nodes[l]) //nolint:gosec // n is a node index
			if open&(1<<l) == 0 || cost < g[l] {
				came[l], g[l] = int8(n), cost //nolint:gosec // node indices are below 24
				f[l] = cost + nodeDist(nodes[l], end)
				open |= 1 << l
			}
		}
	}
	if !reached && closest == from {
		return dst
	}
	start := len(dst)
	for n := closest; n >= 0; n = int(came[n]) {
		dst = append(dst, nodes[n])
		if n == from {
			break
		}
	}
	for i, j := start, len(dst)-1; i < j; i, j = i+1, j-1 {
		dst[i], dst[j] = dst[j], dst[i]
	}
	if hasFinal {
		dst = append(dst, final)
	}
	return dst
}

// latency is the height of back ticks ago.
func (m *Mob) latency(back int) float32 {
	d := m.drag
	return d.lat[(d.latAt-back)&(dragonLatency-1)][1]
}

// dragonPart is the box of a part ahead of the body (the head or the neck), size wide,
// centred half the dragon's height above the point ahead of it, as BDS places it.
func (m *Mob) dragonPart(ahead, size float32) behavior.Box {
	y5 := m.latency(dragonPitchFrom)
	y10 := m.latency(dragonPitchTo)
	a := float64((y5 - y10) * dragonPitchScale * degToRad)
	cosA, sinA := float32(math.Cos(a)), float32(math.Sin(a))
	yaw := float64(m.yaw*degToRad - m.drag.yawSpeed*0.01)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	rise := float32(dragonHeadSitDrop)
	if !m.Flag(behavior.FlagSitting) {
		yh := m.latency(dragonHeadFrom)
		y0 := m.latency(0)
		rise = yh - y0
	}
	p := m.body.Pos
	cx, cz := p.X+sinY*ahead*cosA, p.Z-cosY*ahead*cosA
	cy := p.Y + rise + m.body.Height/2 + sinA*ahead
	h := size / 2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - h, Y: cy - h, Z: cz - h},
		Max: behavior.Vec3{X: cx + h, Y: cy + h, Z: cz + h},
	}
}

// dragonWing is the box of the wing on side (1 or -1), centred dragonWingRise above the
// dragon's middle height.
func (m *Mob) dragonWing(side float32) behavior.Box {
	yaw := float64(m.yaw * degToRad)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	p := m.body.Pos
	cx, cz := p.X+cosY*dragonWingSide*side, p.Z+sinY*dragonWingSide*side
	cy := p.Y + dragonWingRise + m.body.Height/2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - dragonWingW/2, Y: cy - float32(dragonWingH)/2, Z: cz - dragonWingW/2},
		Max: behavior.Vec3{X: cx + dragonWingW/2, Y: cy + float32(dragonWingH)/2, Z: cz + dragonWingW/2},
	}
}

// dragonBody is the body's centre on x and z.
func (m *Mob) dragonBody() (x, z float32) {
	yaw := float64(m.yaw * degToRad)
	return m.body.Pos.X + float32(math.Sin(yaw))*0.5, m.body.Pos.Z - float32(math.Cos(yaw))*0.5
}

// dragonStep is the dragon's move of the tick in place of the physics every other mob
// runs: its crystals, its flight toward the fly target and its hits.
func (m *Mob) dragonStep() {
	d := m.drag
	m.dragonSounds()
	m.body.PrevPos = m.body.Pos
	if d.latAt < 0 {
		for i := range d.lat {
			d.lat[i] = [2]float32{m.yaw, m.body.Pos.Y}
		}
	}
	d.latAt = (d.latAt + 1) & (dragonLatency - 1)
	d.lat[d.latAt] = [2]float32{m.yaw, m.body.Pos.Y}
	m.dragonCrystals()
	if d.target != (behavior.Vec3{}) {
		m.dragonFly()
	}
	m.body.Box = boxAt(m.body.Pos, m.body.Width, m.body.Height)
	if !m.Flag(behavior.FlagSitting) {
		if m.hurtTime == 0 {
			m.dragonWingHits(m.dragonWing(1))
			m.dragonWingHits(m.dragonWing(-1))
		}
		m.dragonBites(m.dragonPart(dragonHeadAhead, dragonHeadSize))
		m.dragonBites(m.dragonPart(dragonNeckAhead, dragonNeckSize))
	}
	// Blocks break while perched too, so the torches on the exit portal pillar go.
	d.inWall = m.dragonWalls()
}

// dragonSounds plays the flap as a wing beat rises and, while it flies, its growl now and
// then, then moves the wing beat on by last tick's move: faster when it dives, slower when
// it flies fast or is in a wall. A silent dragon makes neither sound.
func (m *Mob) dragonSounds() {
	d := m.drag
	sitting := m.Flag(behavior.FlagSitting)
	if !m.flags.Has(behavior.FlagSilent) {
		if cosTurn(d.oldFlap) <= dragonFlapAt && cosTurn(d.flap) >= dragonFlapAt {
			m.PlaySoundAt(soundFlap, m.AttachPos(attachBody))
		}
		if !sitting {
			if d.growl--; d.growl < 0 {
				m.PlaySoundAt(soundMad, m.AttachPos(attachHead))
				d.growl = dragonGrowlMin
				if m.v.rnd != nil {
					d.growl += m.v.rnd.NextInt(dragonGrowlSpread)
				}
			}
		}
	}
	d.oldFlap = d.flap
	if sitting {
		d.flap += dragonFlapSit
		return
	}
	b := &m.body
	dx, dy, dz := b.PrevPos.X-b.Pos.X, b.PrevPos.Y-b.Pos.Y, b.PrevPos.Z-b.Pos.Z
	f := dragonFlapFly / (float32(math.Sqrt(float64(dx*dx+dz*dz)))*10 + 1) * float32(math.Exp2(float64(dy)))
	if d.inWall {
		f *= 0.5
	}
	d.flap += f
}

// cosTurn is the cosine of t whole turns.
func cosTurn(t float32) float32 { return float32(math.Cos(float64(t) * 2 * math.Pi)) }

// dragonFly moves the dragon one tick toward its fly target.
func (m *Mob) dragonFly() {
	d := m.drag
	b := &m.body
	dx, dy, dz := d.target.X-b.Pos.X, d.target.Y-b.Pos.Y, d.target.Z-b.Pos.Z
	distSq := dx*dx + dy*dy + dz*dz
	horiz := float32(math.Sqrt(float64(dx*dx + dz*dz)))
	if horiz > 0 {
		air := b.AirSpeed
		ratio := dy / horiz
		s := air
		if ratio <= air {
			s = max(ratio, -air)
		}
		b.Vel.Y += s * dragonClimb
	}
	m.yaw = wrapDegrees(m.yaw)
	dist := float32(math.Sqrt(float64(distSq)))
	var tx, ty, tz float32
	if dist > 0 {
		tx, ty, tz = dx/dist, dy/dist, dz/dist
	}
	yaw := float64(m.yaw * degToRad)
	lx, ly, lz := float32(math.Sin(yaw)), b.Vel.Y, -float32(math.Cos(yaw))
	if l := float32(math.Sqrt(float64(lx*lx + ly*ly + lz*lz))); l > 0 {
		lx, ly, lz = lx/l, ly/l, lz/l
	}
	align := max((lx*tx+ly*ty+lz*tz)*0.6666667+0.33333334, 0)
	if abs32(dx) > 1e-5 || abs32(dz) > 1e-5 {
		turn := 180 - float32(math.Atan2(float64(dx), float64(dz)))*radToDeg - m.yaw
		turn = min(max(wrapDegrees(turn), -dragonMaxTurn), dragonMaxTurn)
		hs := float32(math.Sqrt(float64(b.Vel.X*b.Vel.X+b.Vel.Z*b.Vel.Z))) + 1
		capped := min(hs, dragonTurnCap)
		k := capped / hs
		if d.turnSpeed != 0 {
			k = d.turnSpeed / capped / hs
		}
		d.yawSpeed = d.yawSpeed*dragonYawDamp + k*turn
		m.yaw += d.yawSpeed * dragonYawStep
	}
	near := 2 / (distSq + 1)
	speed := dragonThrust * (align*near + (1 - near))
	yaw = float64(m.yaw * degToRad)
	b.Vel.X += speed * float32(math.Sin(yaw))
	b.Vel.Z -= speed * float32(math.Cos(yaw))
	move := b.Vel
	if d.inWall {
		move.X, move.Y, move.Z = move.X*dragonWallSlow, move.Y*dragonWallSlow, move.Z*dragonWallSlow
	}
	b.Pos.X, b.Pos.Y, b.Pos.Z = b.Pos.X+move.X, b.Pos.Y+move.Y, b.Pos.Z+move.Z
	vx, vy, vz := b.Vel.X, b.Vel.Y, b.Vel.Z
	if l := float32(math.Sqrt(float64(vx*vx + vy*vy + vz*vz))); l > 0 {
		vx, vy, vz = vx/l, vy/l, vz/l
	}
	drag := dragonDragBase + dragonDragAlign*(vx*lx+vy*ly+vz*lz)
	b.Vel.X, b.Vel.Y, b.Vel.Z = b.Vel.X*drag, b.Vel.Y*dragonDragY, b.Vel.Z*drag
	m.bodyYaw, m.headYaw = m.yaw, m.yaw
}

// abs32 is the absolute value.
func abs32(v float32) float32 { return float32(math.Abs(float64(v))) }

// dragonCrystals counts the crystals on the pillars, heals the dragon from the crystal it
// is bound to, finds a new one now and then, and takes the hit when its crystal is gone.
func (m *Mob) dragonCrystals() {
	h, ok := m.hooks.(DragonHooks)
	if !ok || m.v.r == nil {
		return
	}
	d := m.drag
	if m.ticks%dragonCountEvery == 0 {
		d.crystalBuf = h.EndCrystals(m.v.r, d.crystalBuf[:0], behavior.Box{
			Min: behavior.Vec3{X: -dragonPillarReach, Y: float32(m.v.r.Dimension().Range()[0]), Z: -dragonPillarReach},
			Max: behavior.Vec3{X: dragonPillarReach, Y: float32(m.v.r.Dimension().Range()[1]), Z: dragonPillarReach},
		})
		d.crystals = int32(len(d.crystalBuf)) //nolint:gosec // a handful of crystals
	}
	if d.heal != behavior.NoID {
		at := d.healAt
		d.crystalBuf = h.EndCrystals(m.v.r, d.crystalBuf[:0], behavior.Box{
			Min: behavior.Vec3{X: at.X - 1, Y: at.Y - 1, Z: at.Z - 1},
			Max: behavior.Vec3{X: at.X + 1, Y: at.Y + 1, Z: at.Z + 1},
		})
		alive := false
		for _, c := range d.crystalBuf {
			alive = alive || c.ID == d.heal
		}
		if !alive {
			d.heal = behavior.NoID
			m.do(op{kind: opHurt, n: causeBlockBlast, amount: dragonCrystalHit})
		} else if m.ticks%dragonHealEvery == 0 && m.hp.Value() < m.hp.Max() {
			m.hp.SetValue(min(m.hp.Value()+1, m.hp.Max()))
		}
	}
	if m.v.rnd == nil || m.v.rnd.NextInt(dragonCrystalChance) != 0 {
		return
	}
	bx := m.body.Box
	d.crystalBuf = h.EndCrystals(m.v.r, d.crystalBuf[:0], behavior.Box{
		Min: behavior.Vec3{X: bx.Min.X - dragonCrystalReach, Y: bx.Min.Y - dragonCrystalReach, Z: bx.Min.Z - dragonCrystalReach},
		Max: behavior.Vec3{X: bx.Max.X + dragonCrystalReach, Y: bx.Max.Y + dragonCrystalReach, Z: bx.Max.Z + dragonCrystalReach},
	})
	d.heal = behavior.NoID
	least := float32(dragonCrystalSq)
	p := m.body.Pos
	for _, c := range d.crystalBuf {
		dx, dy, dz := c.Pos.X-p.X, c.Pos.Y-p.Y, c.Pos.Z-p.Z
		if s := dx*dx + dy*dy + dz*dz; s < least {
			d.heal, d.healAt, least = c.ID, c.Pos, s
		}
	}
}

// dragonWingHits knocks back the players and mobs under a wing and hurts them; players in
// creative or spectator mode are left alone.
func (m *Mob) dragonWingHits(w behavior.Box) {
	d := m.drag
	w.Min.X, w.Min.Y, w.Min.Z = w.Min.X-dragonWingGrowX, w.Min.Y-dragonWingGrowY-dragonWingDrop, w.Min.Z-dragonWingGrowX
	w.Max.X, w.Max.Y, w.Max.Z = w.Max.X+dragonWingGrowX, w.Max.Y+dragonWingGrowY-dragonWingDrop, w.Max.Z+dragonWingGrowX
	cx, cz := m.dragonBody()
	d.hitBuf = m.rt.Env.Entities(m.v.r, d.hitBuf[:0], m.id, w)
	for _, a := range d.hitBuf {
		if !a.Alive() || !a.HasHealth() || untouchable(a) {
			continue
		}
		p := a.Pos()
		dx, dz := p.X-cx, p.Z-cz
		sq := max(dx*dx+dz*dz, dragonWingMinSq)
		m.do(op{kind: opDragonPush, id: a.ID(), at: behavior.Vec3{X: dx / sq * dragonWingPush, Y: dragonWingLift, Z: dz / sq * dragonWingPush}})
		m.do(op{kind: opHurtOther, id: a.ID(), other: m.id, n: causeEntityAttack, amount: dragonWingDamage})
	}
}

// untouchable reports a player in creative or spectator mode: the dragon's wings and head
// neither push nor hurt one, as in BDS.
func untouchable(a behavior.Actor) bool { return a.IsPlayer() && a.Invulnerable() }

// dragonBites hurts the players and mobs the head or neck touches.
func (m *Mob) dragonBites(b behavior.Box) {
	d := m.drag
	b.Min.X, b.Min.Y, b.Min.Z = b.Min.X-dragonHeadGrow, b.Min.Y-dragonHeadGrow, b.Min.Z-dragonHeadGrow
	b.Max.X, b.Max.Y, b.Max.Z = b.Max.X+dragonHeadGrow, b.Max.Y+dragonHeadGrow, b.Max.Z+dragonHeadGrow
	d.hitBuf = m.rt.Env.Entities(m.v.r, d.hitBuf[:0], m.id, b)
	for _, a := range d.hitBuf {
		if a.Alive() && a.HasHealth() && !untouchable(a) {
			m.do(op{kind: opHurtOther, id: a.ID(), other: m.id, n: causeEntityAttack, amount: dragonHeadDamage})
		}
	}
}

// dragonWalls breaks the blocks the head, neck and body are in, in that order, and reports
// whether one of them is in a block it could not break. The first part that hits such a
// block stops the check, so the parts after it break nothing that tick.
func (m *Mob) dragonWalls() bool {
	wall := false
	for _, b := range [...]behavior.Box{
		m.dragonPart(dragonHeadAhead, dragonHeadSize),
		m.dragonPart(dragonNeckAhead, dragonNeckSize),
		m.dragonBodyBox(),
	} {
		hit, broke := m.dragonBreak(b)
		wall = wall || hit
		if broke && m.v.rnd != nil {
			r := m.v.rnd
			at := behavior.Vec3{
				X: b.Min.X + r.NextFloat()*(b.Max.X-b.Min.X),
				Y: b.Min.Y + r.NextFloat()*(b.Max.Y-b.Min.Y),
				Z: b.Min.Z + r.NextFloat()*(b.Max.Z-b.Min.Z),
			}
			m.do(op{kind: opLevelEventData, n: dragonBreakEvent, at: at})
		}
		if wall {
			break
		}
	}
	return wall
}

// dragonBodyBox is the body part's box: 5 wide and 3 high, centred at the dragon's middle
// height.
func (m *Mob) dragonBodyBox() behavior.Box {
	x, z := m.dragonBody()
	y := m.body.Pos.Y + m.body.Height/2
	return behavior.Box{Min: behavior.Vec3{X: x - 2.5, Y: y - 1.5, Z: z - 2.5}, Max: behavior.Vec3{X: x + 2.5, Y: y + 1.5, Z: z + 2.5}}
}

// DragonParts is how many part boxes an ender dragon has: head, neck, body, three tail
// parts and two wings.
const DragonParts = 8

// Dragon tail parts: how many, their size and how far back each one sits.
const (
	// dragonTails is how many tail parts it has.
	dragonTails = 3
	// dragonTailSize is each tail part's width and height.
	dragonTailSize = 2
	// dragonTailBack is how far behind the body the tail starts.
	dragonTailBack = 1.5
	// dragonTailLatency is the latency record the first tail part follows; each next one
	// follows dragonTailLatencyStep ticks further back.
	dragonTailLatency, dragonTailLatencyStep = 4, 2
)

// DragonPartBoxes writes an ender dragon's part boxes into dst, in the order head, neck,
// body, the three tail parts and the two wings, and reports false for any other mob.
func (m *Mob) DragonPartBoxes(dst *[DragonParts]behavior.Box) bool {
	if m.drag == nil || m.drag.latAt < 0 {
		return false
	}
	dst[0] = m.dragonPart(dragonHeadAhead, dragonHeadSize)
	dst[1] = m.dragonPart(dragonNeckAhead, dragonNeckSize)
	dst[2] = m.dragonBodyBox()
	for i := range dragonTails {
		dst[3+i] = m.dragonTail(i)
	}
	dst[3+dragonTails] = m.dragonWing(1)
	dst[4+dragonTails] = m.dragonWing(-1)
	return true
}

// dragonTail is the box of tail part i (0 is the one next to the body): it trails the
// body along the yaw and height of earlier ticks.
func (m *Mob) dragonTail(i int) behavior.Box {
	d := m.drag
	at := d.lat[(d.latAt-dragonPitchFrom)&(dragonLatency-1)]
	was := d.lat[(d.latAt-dragonTailLatency-dragonTailLatencyStep*i)&(dragonLatency-1)]
	a := float64((m.latency(dragonPitchFrom) - m.latency(dragonPitchTo)) * dragonPitchScale * degToRad)
	cosA, sinA := float32(math.Cos(a)), float32(math.Sin(a))
	yaw := float64(m.yaw * degToRad)
	sinY, cosY := float32(math.Sin(yaw)), float32(math.Cos(yaw))
	turn := yaw + float64(wrapDegrees(was[0]-at[0])*degToRad)
	sinT, cosT := float32(math.Sin(turn)), float32(math.Cos(turn))
	c := float32(dragonTailSize * (i + 1))
	p := m.body.Pos
	cx := p.X - (c*sinT+sinY*dragonTailBack)*cosA
	cz := p.Z + (c*cosT+cosY*dragonTailBack)*cosA
	cy := p.Y + (was[1] - at[1]) - (c+dragonTailBack)*sinA + dragonTailBack
	h := float32(dragonTailSize) / 2
	return behavior.Box{
		Min: behavior.Vec3{X: cx - h, Y: cy - h, Z: cz - h},
		Max: behavior.Vec3{X: cx + h, Y: cy + h, Z: cz + h},
	}
}

// dragonBreak breaks the blocks in b. hit reports a block it could not break, broke one
// it broke.
func (m *Mob) dragonBreak(b behavior.Box) (hit, broke bool) {
	grief := m.rt.Env.MobGriefing()
	reg := m.v.blocks.reg
	for x := floor32(b.Min.X); x <= floor32(b.Max.X); x++ {
		for y := floor32(b.Min.Y); y <= floor32(b.Max.Y); y++ {
			for z := floor32(b.Min.Z); z <= floor32(b.Max.Z); z++ {
				p := path.Pos{X: x, Y: y, Z: z}
				name := reg.Name(m.v.block(p, 0))
				if dragonSkips[name] {
					continue
				}
				if !grief || dragonImmune[name] {
					hit = true
					continue
				}
				broke = true
				m.do(op{kind: opBreakBlock, pos: behavior.Pos{X: x, Y: y, Z: z}, id: m.id})
			}
		}
	}
	return hit, broke
}

// dragonSkips are the blocks the dragon flies through as if they were not there.
var dragonSkips = map[string]bool{
	blockname.Air: true, blockname.StructureVoid: true, blockname.LightBlock0: true, blockname.LightBlock1: true,
	blockname.LightBlock2: true, blockname.LightBlock3: true, blockname.LightBlock4: true, blockname.LightBlock5: true,
	blockname.LightBlock6: true, blockname.LightBlock7: true, blockname.LightBlock8: true, blockname.LightBlock9: true,
	blockname.LightBlock10: true, blockname.LightBlock11: true, blockname.LightBlock12: true, blockname.LightBlock13: true,
	blockname.LightBlock14: true, blockname.LightBlock15: true, blockname.Fire: true, blockname.SoulFire: true,
}

// dragonImmune are the blocks the dragon cannot break.
var dragonImmune = map[string]bool{
	blockname.Bedrock: true, blockname.Obsidian: true, blockname.CryingObsidian: true, blockname.RespawnAnchor: true,
	blockname.EndStone: true, blockname.EndPortalFrame: true, blockname.EndPortal: true, blockname.EndGateway: true,
	blockname.IronBars: true, blockname.ReinforcedDeepslate: true, blockname.Barrier: true, blockname.Allow: true,
	blockname.Deny: true, blockname.BorderBlock: true, blockname.CommandBlock: true, blockname.RepeatingCommandBlock: true,
	blockname.ChainCommandBlock: true, blockname.StructureBlock: true, blockname.Jigsaw: true,
}

// dragonHurt is the dragon's own say on damage: it notices only damage from a player or a
// block explosion, none while dying, and a projectile bounces off it while it sits.
// /kill's self destruct always goes through, even while it flies to the podium to die.
// It reports the damage left and whether any is.
func (m *Mob) dragonHurt(amount float32, cause int, attacker behavior.Actor) (float32, bool) {
	d := m.drag
	if cause == causeSelfDestruct {
		return amount, true
	}
	if d.dying || amount < dragonMinDamage || cause == causeSuffocation {
		return 0, false
	}
	if (attacker == nil || !attacker.IsPlayer()) && cause != causeBlockBlast {
		return 0, false
	}
	if m.Flag(behavior.FlagSitting) && cause == causeProjectile {
		return 0, false
	}
	return amount, true
}

// dragonSatHurt adds the health the sitting dragon really lost to a hit (after the hurt
// cooldown and armor, from before to after its death check) to its sitting damage, as BDS
// does; past a quarter of its health it takes off. Hits the cooldown swallowed add nothing.
func (m *Mob) dragonSatHurt(before float32) {
	if !m.isDragon() || !m.Flag(behavior.FlagSitting) {
		return
	}
	d := m.drag
	d.sitDamage += before - m.hp.Value()
	if d.sitDamage > m.hp.Max()*dragonSitShare {
		d.sitDamage = 0
		m.fire(onStartTakeoff, nil)
	}
}

// dragonDies starts the dragon's death when the damage would kill it: it keeps 1 health
// and its death goal flies it to the podium. /kill's self destruct skips this, as in BDS:
// the dragon dies where it is. It reports that it did.
func (m *Mob) dragonDies(attacker behavior.Actor, cause int) bool {
	if !m.isDragon() || m.drag.dying || !m.Dead() || cause == causeSelfDestruct {
		return false
	}
	m.drag.dying = true
	m.hp.SetValue(1)
	m.fire(onDeath, attacker)
	return true
}
