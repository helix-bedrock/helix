package mob

import (
	"math"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// The shulker: BDS 1.26.60 writes it as its own class. On top of its components:
//
//   - it sits in one block (actor data 67, with 66 set once it has one) and sticks to a face
//     of a block next to it (actor data 65: 0 the block below, 1 above, 2 north, 3 south,
//     4 west, 5 east). Each tick it stands in the middle of its block's floor. When the
//     block it sticks to cannot hold it, or the side it opens towards is taken, it picks
//     the first face that works; when none does, or another shulker is in its block, it
//     teleports. A shulker that rides sticks to the block below and does not move itself.
//   - when it moves to another block (pushed), that block becomes its own and the shell
//     closes;
//   - a teleport tries up to 5 random blocks up to 8 away: an air block above the bottom
//     of the world, with no shulker in it, and a face to stick to. It plays the teleport
//     sound and posts the teleport game event where it was, closes its shell and drops its
//     target;
//   - closed, its armour is 20 and projectile hits do nothing; open, its armour is 0;
//   - fire and lava damage teleports it and does no damage;
//   - a hit inside a piston or a piston arm moves its block out along the piston's facing
//     and does no damage;
//   - a hit it lives through while under half its health teleports it 1 time in 4;
//   - a shulker bullet that hits it open teleports it, and then, with fewer than 2 other
//     shulkers in its box made 8 times as big, always (1 more in 5 less likely for each
//     other shulker after the first) leaves a new shulker of its colour where it was;
//   - it cannot spawn in a block another shulker is in.
const (
	// shulkerBulletType is the projectile that makes an open shulker teleport and copy.

	// dataAttachFace, dataAttached and dataAttachPos are the face, the attached flag and the
	// block, as actor data.
	dataAttachFace = protocol.EntityDataKeyAttachFace
	dataAttached   = protocol.EntityDataKeyAttached
	dataAttachPos  = protocol.EntityDataKeyAttachedPosition

	// shulkerArmor is its armour while closed.
	shulkerArmor = 20
	// shulkerTeleportTries are the random blocks a teleport tries, shulkerTeleportReach how
	// far it reaches on each axis.
	shulkerTeleportTries = 5
	shulkerTeleportReach = 8
	// shulkerHurtTeleport is the 1 in n chance a hit under half health teleports it.
	shulkerHurtTeleport = 4
	// shulkerCopyBox is how many times bigger than its box the box is where the other
	// shulkers are counted, shulkerCopyOdds how much each lowers the chance of a copy.
	shulkerCopyBox  = 8
	shulkerCopyOdds = 5

	// gameEventTeleport is the teleport game event.
	gameEventTeleport = "teleport"

	faceDown, faceTop = 0, 1
)

// shulkerFaces are the steps from the shulker's block to the block it sticks to, by face.
var shulkerFaces = [6]behavior.Pos{{Y: -1}, {Y: 1}, {Z: -1}, {Z: 1}, {X: -1}, {X: 1}}

// shulkerState is where the shulker sits.
type shulkerState struct {
	// face is the face it sticks to, pos its block; attached is set once it has one.
	face     uint8
	pos      behavior.Pos
	attached bool
	// sent is set once the actor data was written.
	sent bool
	// waitSeat is set on a shulker loaded from disk until its first tick has passed: the
	// vehicle it was saved in seats it again on its own tick, and until then the shulker must
	// not fit its box to a block or stick to one, as in BDS it is riding from the moment it
	// loads.
	waitSeat bool
	// peek is how far open the shell is drawn, 0 shut to 1 fully open: each tick it moves
	// shulkerPeekStep toward the peek actor data over 100, as BDS animates it, and the box
	// grows with it.
	peek float32
}

// shulkerPeekStep is how far the shell's opening moves toward its target each tick.
const shulkerPeekStep = 0.05

func addPos(a, b behavior.Pos) behavior.Pos {
	return behavior.Pos{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z}
}

func subPos(a, b behavior.Pos) behavior.Pos {
	return behavior.Pos{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z}
}

// IsShulker reports a shulker.
func (m *Mob) IsShulker() bool { return m.class.shulker }

// startShulker gives a new shulker its block-sized box at once, as in BDS; a loaded one keeps the
// default size until its first tick off a vehicle (shulkerTick).
func (m *Mob) startShulker(how definition.InitMethod) {
	if how == definition.InitLoaded {
		m.shulker.waitSeat = true
		return
	}
	m.setSize(1, 1)
}

// shulkerSend writes the four actor data values a shulker always has.
func (m *Mob) shulkerSend() {
	s := &m.shulker
	attached := int16(0)
	if s.attached {
		attached = 1
	}
	m.setData(dataAttachFace, s.face)
	m.setData(dataAttached, attached)
	m.setData(dataAttachPos, protocol.BlockPos{s.pos.X, s.pos.Y, s.pos.Z})
	if _, ok := m.lookupInt(state.DataPeek); !ok {
		m.setData(state.DataPeek, int32(0))
	}
	s.sent = true
}

// setShulkerFace changes the face it sticks to.
func (m *Mob) setShulkerFace(f uint8) {
	m.shulker.face = f
	m.shulkerSend()
}

// setShulkerBlock makes p the shulker's block.
func (m *Mob) setShulkerBlock(p behavior.Pos) {
	m.shulker.pos, m.shulker.attached = p, true
	m.shulkerSend()
}

// ShulkerOpen reports the shell open: its peek actor data above 0.
func (m *Mob) ShulkerOpen() bool {
	v, _ := m.lookupInt(state.DataPeek)
	return v != 0
}

// closeShulker shuts the shell, as BDS writes the peek actor data.
func (m *Mob) closeShulker() {
	if m.ShulkerOpen() {
		m.setData(state.DataPeek, int32(0))
	}
}

// ShulkerArmor is the armour BDS gives a shulker in place of what it wears: 20 closed, 0
// open; ok is false for any other mob.
func (m *Mob) ShulkerArmor() (armor float32, ok bool) {
	if !m.class.shulker {
		return 0, false
	}
	if m.ShulkerOpen() {
		return 0, true
	}
	return shulkerArmor, true
}

// shulkerBlockName is the name of the block at p.
func (m *Mob) shulkerBlockName(p behavior.Pos) string {
	return m.rt.Blocks.reg.Name(m.v.block(p, 0))
}

// shulkerSolid matches BDS's solid blocking block test at p.
func (m *Mob) shulkerSolid(p behavior.Pos) bool {
	in := m.v.blocks.Path(m.v.block(p, 0))
	return in.Solid && in.SolidBlocking
}

// shulkerCanStick reports that the block at p holds a shulker sticking to it by face: a
// moving block, or a solid blocking one (a piston below does not hold one).
func (m *Mob) shulkerCanStick(p behavior.Pos, face uint8) bool {
	name := m.shulkerBlockName(p)
	if name == blockname.MovingBlock {
		return true
	}
	return m.shulkerSolid(p) && (face != faceDown || name != blockname.Piston)
}

// shulkerAt reports another shulker standing in block p.
func (m *Mob) shulkerAt(p behavior.Pos) bool {
	if m.v.r == nil {
		return false
	}
	b := behavior.Box{
		Min: behavior.Vec3{X: float32(p.X) - 1, Y: float32(p.Y) - 1, Z: float32(p.Z) - 1},
		Max: behavior.Vec3{X: float32(p.X) + 2, Y: float32(p.Y) + 2, Z: float32(p.Z) + 2},
	}
	m.pushNear = m.rt.Env.Entities(m.v.r, m.pushNear[:0], m.id, b)
	defer clear(m.pushNear)
	for _, e := range m.pushNear {
		if e.Type() == m.typ && blockOf(e.Pos()) == p {
			return true
		}
	}
	return false
}

// shulkerFindFace sticks the shulker in block p to the first face, down, up, north, south,
// west then east, whose block holds it and whose other side is free of blocks and shulkers.
func (m *Mob) shulkerFindFace(p behavior.Pos) bool {
	for f, d := range shulkerFaces {
		face := uint8(f) //nolint:gosec // 6 faces
		if !m.shulkerCanStick(addPos(p, d), face) {
			continue
		}
		opp := subPos(p, d)
		if m.shulkerSolid(opp) || m.shulkerAt(opp) {
			continue
		}
		if m.shulker.face != face {
			m.setShulkerFace(face)
		}
		return true
	}
	return false
}

// shulkerTick is the shulker's own tick, before it moves. Runs: move.
func (m *Mob) shulkerTick() {
	if m.v.r == nil {
		return
	}
	s := &m.shulker
	if !s.sent {
		m.shulkerSend()
	}
	// While riding, BDS leaves the box as it is, so a shulker loaded in a minecart keeps the
	// default mob size until it gets out. A new shulker is given its box in NewWithEvent.
	if m.ride.vehicle != behavior.NoID {
		if s.face != faceDown {
			m.setShulkerFace(faceDown)
		}
		m.stepShulkerPeek()
		return
	}
	m.stepShulkerPeek()
	if s.waitSeat {
		s.waitSeat = false
		return
	}
	// A shulker's actor data carries a 1 by 1 size, not the default mob size, as in BDS.
	if m.defW != 1 || m.defH != 1 {
		m.setSize(1, 1)
	}
	if !s.attached {
		m.setShulkerBlock(blockOf(behavior.Vec3{X: m.body.Pos.X, Y: m.body.Pos.Y + 0.5, Z: m.body.Pos.Z}))
	}
	p, d := s.pos, shulkerFaces[s.face]
	stick := m.shulkerCanStick(addPos(p, d), s.face)
	opp := subPos(p, d)
	var move bool
	if m.shulkerSolid(opp) {
		taken := m.shulkerAt(p)
		move = !m.shulkerFindFace(p) || taken
	} else {
		free := !m.shulkerAt(opp)
		move = m.shulkerAt(p)
		if !free || !stick {
			move = !m.shulkerFindFace(p) || move
		}
	}
	if move && m.shulkerTeleport() {
		p = s.pos
	}
	m.body.Pos = behavior.Vec3{X: float32(p.X) + 0.5, Y: float32(p.Y), Z: float32(p.Z) + 0.5}
	m.body.Vel = behavior.Vec3{}
	m.fitShulkerBox()
}

// stepShulkerPeek moves the shell's drawn opening one step toward the peek actor data.
func (m *Mob) stepShulkerPeek() {
	v, _ := m.lookupInt(state.DataPeek)
	target := float32(v) / 100
	s := &m.shulker
	switch {
	case s.peek < target:
		s.peek = min(s.peek+shulkerPeekStep, target)
	case s.peek > target:
		s.peek = max(s.peek-shulkerPeekStep, target)
	}
}

// fitShulkerBox gives the shulker its box as BDS works it out: its block, 0.98 high, grown
// out of the face it sticks to by how far the shell is open (eased, so it grows slowly at
// first), and shrunk by shulkerBoxShrink on every side. The width is the box's wider side and
// the height its height; the box stays put until the next fit, whatever the movement does.
func (m *Mob) fitShulkerBox() {
	open := 0.5 - 0.5*float32(math.Cos(float64(m.shulker.peek)*math.Pi))
	p := m.body.Pos
	lo := behavior.Vec3{X: p.X - 0.5, Y: p.Y, Z: p.Z - 0.5}
	hi := behavior.Vec3{X: p.X + 0.5, Y: p.Y + shulkerBoxHeight, Z: p.Z + 0.5}
	switch m.shulker.face {
	case faceDown:
		hi.Y += open
	case faceTop:
		lo.Y -= open
	case 2:
		hi.Z += open
	case 3:
		lo.Z -= open
	case 4:
		hi.X += open
	case 5:
		lo.X -= open
	}
	lo = behavior.Vec3{X: lo.X + shulkerBoxShrink, Y: lo.Y + shulkerBoxShrink, Z: lo.Z + shulkerBoxShrink}
	hi = behavior.Vec3{X: hi.X - shulkerBoxShrink, Y: hi.Y - shulkerBoxShrink, Z: hi.Z - shulkerBoxShrink}
	m.body.Box = behavior.Box{Min: lo, Max: hi}
	m.body.Width = max(hi.X-lo.X, hi.Z-lo.Z)
	m.body.Height = hi.Y - lo.Y
	m.customBox = true
}

const (
	// shulkerBoxHeight is a shut shulker's box height before the shrink, in blocks.
	shulkerBoxHeight = 0.98
	// shulkerBoxShrink is how much each side of the shulker's box is pulled in, in blocks.
	shulkerBoxShrink = 0.0001
)

// shulkerMoved makes the block the shulker moved into its own and closes its shell. Runs:
// move, after the body moved.
func (m *Mob) shulkerMoved() {
	p := blockOf(behavior.Vec3{X: m.body.Pos.X, Y: m.body.Pos.Y + 0.5, Z: m.body.Pos.Z})
	if m.shulker.attached && p == m.shulker.pos {
		return
	}
	m.setShulkerBlock(p)
	m.closeShulker()
}

// shulkerTeleport tries 5 random blocks around the shulker's own; it reports whether it moved.
// A dead shulker counts as moved. Its body follows on its next tick.
func (m *Mob) shulkerTeleport() bool {
	if m.Dead() {
		return true
	}
	if m.stateEnv.World == nil || m.v.r == nil {
		return false
	}
	rnd := m.stateEnv.World.Random()
	at := blockOf(behavior.Vec3{X: m.body.Pos.X, Y: m.body.Pos.Y + 0.5, Z: m.body.Pos.Z})
	for range shulkerTeleportTries {
		x := rnd.NextInt(2*shulkerTeleportReach+1) - shulkerTeleportReach
		y := rnd.NextInt(2*shulkerTeleportReach+1) - shulkerTeleportReach
		z := rnd.NextInt(2*shulkerTeleportReach+1) - shulkerTeleportReach
		if m.shulkerTeleportTo(behavior.Pos{X: at.X + x, Y: at.Y + y, Z: at.Z + z}) {
			return true
		}
	}
	return false
}

// shulkerTeleportTo moves the shulker to block p when it can sit there.
func (m *Mob) shulkerTeleportTo(p behavior.Pos) bool {
	if m.v.block(p, 0) != m.rt.Blocks.reg.Air() || p.Y <= m.stateEnv.World.MinHeight() ||
		m.shulkerAt(p) || !m.shulkerFindFace(p) {
		return false
	}
	m.PlaySoundAt(soundTeleport, m.body.Pos)
	m.postGameEvent(gameEventTeleport, m.body.Pos)
	m.setShulkerBlock(p)
	m.closeShulker()
	m.SetTarget(behavior.NoID)
	return true
}

// shulkerHurt matches BDS before the damage lands: fire and lava teleport the shulker,
// projectiles do nothing to it closed, and a hit inside a piston or its arm moves it out;
// each of these stops the damage. Runs: whoever hurts the mob.
func (m *Mob) shulkerHurt(cause int, _ float32, _ behavior.Actor) (stop bool) {
	if m.v.r == nil {
		return false
	}
	switch {
	case cause == CauseFire || cause == CauseLava:
		m.shulkerTeleport()
		return true
	case cause == CauseProjectile && !m.ShulkerOpen():
		return true
	}
	if !m.shulker.attached {
		return false
	}
	id := m.v.block(m.shulker.pos, 0)
	if name := m.rt.Blocks.reg.Name(id); name != blockname.Piston && name != blockname.PistonArmCollision {
		return false
	}
	facing, _ := m.rt.Blocks.reg.States(id)[statename.FacingDirection].(int32)
	if facing < 0 || int(facing) >= len(shulkerFaces) {
		return false
	}
	m.setShulkerBlock(subPos(m.shulker.pos, shulkerFaces[facing]))
	return true
}

// shulkerHurtEffects matches BDS after the damage was dealt: under half its health, a hit
// teleports it 1 time in 4. Runs: whoever hurts the mob.
func (m *Mob) shulkerHurtEffects(float32) {
	if m.stateEnv.World == nil {
		return
	}
	health, most := float64(int32(m.hp.Value())), float64(int32(m.hp.Max()))
	if most*0.5 > health && m.stateEnv.World.Random().NextInt(shulkerHurtTeleport) == 0 {
		m.shulkerTeleport()
	}
}

// ShulkerBulletHit is a shulker bullet's hit that dealt damage to the mob: an open shulker
// teleports and may leave a copy of itself, of its colour, where it was. Runs: the bullet's
// tick, owner of the region.
func (m *Mob) ShulkerBulletHit() {
	if !m.class.shulker || m.Dead() || !m.ShulkerOpen() || m.stateEnv.World == nil || m.v.r == nil {
		return
	}
	box := m.body.Box
	if !m.shulkerTeleport() {
		return
	}
	c := behavior.Vec3{X: (box.Min.X + box.Max.X) / 2, Y: (box.Min.Y + box.Max.Y) / 2, Z: (box.Min.Z + box.Max.Z) / 2}
	h := behavior.Vec3{
		X: (box.Max.X - box.Min.X) * shulkerCopyBox / 2,
		Y: (box.Max.Y - box.Min.Y) * shulkerCopyBox / 2,
		Z: (box.Max.Z - box.Min.Z) * shulkerCopyBox / 2,
	}
	near := m.rt.Env.Entities(m.v.r, nil, m.id, behavior.Box{
		Min: behavior.Vec3{X: c.X - h.X, Y: c.Y - h.Y, Z: c.Z - h.Z},
		Max: behavior.Vec3{X: c.X + h.X, Y: c.Y + h.Y, Z: c.Z + h.Z},
	})
	n := 0
	for _, e := range near {
		if e.Type() == m.typ {
			n++
		}
	}
	if float32(n-1)/shulkerCopyOdds > m.stateEnv.World.Random().NextFloat() {
		return
	}
	m.do(op{kind: opShulkerCopy})
}

// shulkerCopy spawns the copy where the shulker is, with its colour. Runs: Apply.
func (m *Mob) shulkerCopy() {
	h, ok := m.hooks.(SpawnHooks)
	if !ok {
		return
	}
	if c := h.SpawnEntity(m, m.typ, "", spawnSpawned); c != nil {
		c.RestoreIntData(state.DataVariant, m.Variant())
	}
}

// ShulkerSave is what a shulker keeps in its save: its face, its block (when it has one)
// and its peek; ok is false for any other mob.
func (m *Mob) ShulkerSave() (face uint8, pos behavior.Pos, attached bool, peek int32, ok bool) {
	if !m.class.shulker {
		return 0, behavior.Pos{}, false, 0, false
	}
	peek, _ = m.lookupInt(state.DataPeek)
	return m.shulker.face, m.shulker.pos, m.shulker.attached, peek, true
}

// RestoreShulker puts back a saved shulker's face, block (when hasPos) and peek. Runs:
// before the mob's first tick.
func (m *Mob) RestoreShulker(face uint8, pos behavior.Pos, hasPos bool, peek int32) {
	if int(face) < len(shulkerFaces) {
		m.shulker.face = face
	}
	if hasPos {
		m.shulker.pos, m.shulker.attached = pos, true
	}
	m.setData(state.DataPeek, peek)
	m.shulkerSend()
}

// The level sound events played here, by number.
var (
	// soundTeleport is the teleport sound.
	soundTeleport = soundNumber(packet.SoundEventTeleport)
)
