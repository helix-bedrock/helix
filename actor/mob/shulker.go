package mob

import (
	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/helix-data/blockname"
	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/actor/mob/shulker"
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
	// dataAttachFace, dataAttached and dataAttachPos are the face, the attached flag and the
	// block, as actor data.
	dataAttachFace = protocol.EntityDataKeyAttachFace
	dataAttached   = protocol.EntityDataKeyAttached
	dataAttachPos  = protocol.EntityDataKeyAttachedPosition
)

// IsShulker reports a shulker.
func (m *Mob) IsShulker() bool { return m.class.shulker }

// startShulker gives a new shulker its block-sized box at once, as in BDS; a loaded one keeps the
// default size until its first tick off a vehicle (shulkerTick).
func (m *Mob) startShulker(how definition.InitMethod) {
	if how == definition.InitLoaded {
		m.shulker.WaitSeat = true
		return
	}
	m.setSize(shulker.Size, shulker.Size)
}

// shulkerSend writes the four actor data values a shulker always has.
func (m *Mob) shulkerSend() {
	s := &m.shulker
	attached := int16(0)
	if s.Attached {
		attached = 1
	}
	m.setData(dataAttachFace, s.Face)
	m.setData(dataAttached, attached)
	m.setData(dataAttachPos, protocol.BlockPos{s.Pos.X, s.Pos.Y, s.Pos.Z})
	if _, ok := m.lookupInt(state.DataPeek); !ok {
		m.setData(state.DataPeek, int32(0))
	}
	s.Sent = true
}

// setShulkerFace changes the face it sticks to.
func (m *Mob) setShulkerFace(f uint8) {
	m.shulker.Face = f
	m.shulkerSend()
}

// setShulkerBlock makes p the shulker's block.
func (m *Mob) setShulkerBlock(p behavior.Pos) {
	m.shulker.Sit(p)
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
	return shulker.Armor(m.ShulkerOpen()), true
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
	return m.shulkerSolid(p) && (face != shulker.Down || name != blockname.Piston)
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
	for face := range shulker.Faces {
		if !m.shulkerCanStick(shulker.Support(p, face), face) {
			continue
		}
		opp := shulker.Opens(p, face)
		if m.shulkerSolid(opp) || m.shulkerAt(opp) {
			continue
		}
		if m.shulker.Face != face {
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
	if !s.Sent {
		m.shulkerSend()
	}
	// While riding, BDS leaves the box as it is, so a shulker loaded in a minecart keeps the
	// default mob size until it gets out. A new shulker is given its box in NewWithEvent.
	if m.ride.vehicle != behavior.NoID {
		if s.Face != shulker.Down {
			m.setShulkerFace(shulker.Down)
		}
		m.stepShulkerPeek()
		return
	}
	m.stepShulkerPeek()
	if s.WaitSeat {
		s.WaitSeat = false
		return
	}
	// A shulker's actor data carries a 1 by 1 size, not the default mob size, as in BDS.
	if m.defW != shulker.Size || m.defH != shulker.Size {
		m.setSize(shulker.Size, shulker.Size)
	}
	if !s.Attached {
		m.setShulkerBlock(blockOf(behavior.Vec3{X: m.body.Pos.X, Y: m.body.Pos.Y + 0.5, Z: m.body.Pos.Z}))
	}
	p := s.Pos
	stick := m.shulkerCanStick(shulker.Support(p, s.Face), s.Face)
	opp := shulker.Opens(p, s.Face)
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
		p = s.Pos
	}
	m.body.Pos = behavior.Vec3{X: float32(p.X) + 0.5, Y: float32(p.Y), Z: float32(p.Z) + 0.5}
	m.body.Vel = behavior.Vec3{}
	m.fitShulkerBox()
}

// stepShulkerPeek moves the shell's drawn opening one step toward the peek actor data.
func (m *Mob) stepShulkerPeek() {
	peek, _ := m.lookupInt(state.DataPeek)
	m.shulker.Step(peek)
}

// fitShulkerBox gives the shulker its box. The width is the box's wider side and the height its
// height; the box stays put until the next fit, whatever the movement does.
func (m *Mob) fitShulkerBox() {
	b := m.shulker.Box(m.body.Pos)
	m.body.Box = b
	m.body.Width = max(b.Max.X-b.Min.X, b.Max.Z-b.Min.Z)
	m.body.Height = b.Max.Y - b.Min.Y
	m.customBox = true
}

// shulkerMoved makes the block the shulker moved into its own and closes its shell. Runs:
// move, after the body moved.
func (m *Mob) shulkerMoved() {
	p := blockOf(behavior.Vec3{X: m.body.Pos.X, Y: m.body.Pos.Y + 0.5, Z: m.body.Pos.Z})
	if m.shulker.Attached && p == m.shulker.Pos {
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
	for range shulker.TeleportTries {
		if m.shulkerTeleportTo(shulker.TeleportSpot(at, rnd)) {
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
	m.postGameEvent(shulker.EventTeleport, m.body.Pos)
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
	if !m.shulker.Attached {
		return false
	}
	id := m.v.block(m.shulker.Pos, 0)
	if name := m.rt.Blocks.reg.Name(id); name != blockname.Piston && name != blockname.PistonArmCollision {
		return false
	}
	facing, _ := m.rt.Blocks.reg.States(id)[statename.FacingDirection].(int32)
	if facing < 0 || facing >= int32(shulker.Faces) {
		return false
	}
	m.setShulkerBlock(shulker.Opens(m.shulker.Pos, uint8(facing)))
	return true
}

// shulkerHurtEffects matches BDS after the damage was dealt: under half its health, a hit
// teleports it 1 time in 4. Runs: whoever hurts the mob.
func (m *Mob) shulkerHurtEffects(float32) {
	if m.stateEnv.World == nil {
		return
	}
	if shulker.HurtTeleports(int32(m.hp.Value()), int32(m.hp.Max()), m.stateEnv.World.Random()) {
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
	near := m.rt.Env.Entities(m.v.r, nil, m.id, shulker.CopyArea(box))
	n := 0
	for _, e := range near {
		if e.Type() == m.typ {
			n++
		}
	}
	if !shulker.Copies(n, m.stateEnv.World.Random()) {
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
	return m.shulker.Face, m.shulker.Pos, m.shulker.Attached, peek, true
}

// RestoreShulker puts back a saved shulker's face, block (when hasPos) and peek. Runs:
// before the mob's first tick.
func (m *Mob) RestoreShulker(face uint8, pos behavior.Pos, hasPos bool, peek int32) {
	if face < shulker.Faces {
		m.shulker.Face = face
	}
	if hasPos {
		m.shulker.Sit(pos)
	}
	m.setData(state.DataPeek, peek)
	m.shulkerSend()
}

// The level sound events played here, by number.
var (
	// soundTeleport is the teleport sound.
	soundTeleport = soundNumber(packet.SoundEventTeleport)
)
