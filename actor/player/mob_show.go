package player

import (
	"maps"
	"math"
	"reflect"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/actor/mob"
	"github.com/helix-bedrock/helix/world"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// metadata is the mob's actor data: flags, size, air, its target's unique ID (0 for none,
// as BDS writes it) and what its components wrote.
func (m *Mob) metadata() protocol.EntityMetadata {
	md := make(protocol.EntityMetadata, 16)
	m.fillMetadata(md)
	return md
}

// fillMetadata writes the mob's actor data (see metadata) into md, which should be empty.
func (m *Mob) fillMetadata(md protocol.EntityMetadata) {
	f := m.m.Flags()
	w, h := m.m.SyncedSize()
	air, maxAir := m.m.Air()
	md[protocol.EntityDataKeyFlags] = int64(f[0])    //nolint:gosec // a bit set sent as int64
	md[protocol.EntityDataKeyFlagsTwo] = int64(f[1]) //nolint:gosec // a bit set sent as int64
	md[protocol.EntityDataKeyWidth], md[protocol.EntityDataKeyHeight] = w, h
	md[protocol.EntityDataKeyScale] = m.m.Scale()
	md[protocol.EntityDataKeyAirSupply], md[protocol.EntityDataKeyAirSupplyMax] = air, maxAir
	md[protocol.EntityDataKeyTarget] = targetData(m.m.Target())
	md[protocol.EntityDataKeyVisibleMobEffects] = m.visibleEffects()
	// The ambient sound timing every BDS actor sends (actorDefaults); the client plays
	// the mob's ambient sound from it. minecraft:ambient_sound_interval overrides it below.
	md[protocol.EntityDataKeyAmbientSoundInterval] = float32(8)
	md[protocol.EntityDataKeyAmbientSoundIntervalRange] = float32(16)
	md[protocol.EntityDataKeyAmbientSoundEventName] = ambientSound
	if v, ok := mob.FlierAmbientInterval(m.m.Type()); ok {
		md[protocol.EntityDataKeyAmbientSoundInterval] = v
	}
	if v, ok := mob.ZombieAux(m.m.Type()); ok {
		md[protocol.EntityDataKeyAuxValueData] = v
	}
	for _, d := range m.m.ActorData() {
		md[uint32(d.Key)] = dataWireValue(uint32(d.Key), d.Value) //nolint:gosec // actor data keys are small
	}
	if m.aimTarget != 0 {
		md[protocol.EntityDataKeyAimAssistPriorityActorID] = m.aimTarget.Data()
	}
	if m.stand != nil {
		md[protocol.EntityDataKeyPoseIndex] = m.stand.pose
	}
	m.witherData(md)
}

// targetData is a target as actor data 6: its unique ID, or 0 for none as BDS writes it.
// The client raises a skeleton's bow for any other value, so NoID (-1) must not go out.
func targetData(id behavior.ID) int64 {
	if id == behavior.NoID {
		return 0
	}
	return int64(id)
}

// spawnPackets show the mob. Not yet compared with what BDS sends.
func (m *Mob) spawnPackets(e *world.Entity) []packet.Packet {
	pitch, yaw, head, body := m.m.Rotation()
	if m.m.IsShulker() && m.shownOnce {
		yaw, head, body = 0, 0, 0
	}
	m.shownOnce = true
	a := m.currentAttrs()
	m.sentAttrs, m.sentBody = a, m.bodyItem()
	attrs := []protocol.AttributeValue{
		{Name: attrHealthName, Value: m.m.HealthValue(), Max: a.maxHealth},
		{Name: attrMovementName, Value: a.speed, Max: math.MaxFloat32},
	}
	// A rider's client jumps a horse it steers by the horse's jump strength.
	if a.hasJump {
		attrs = append(attrs, protocol.AttributeValue{Name: attrJumpStrengthName, Value: a.jump, Max: max(a.jumpMax, a.jump)})
	}
	md := m.shownData()
	pks := m.spawnEquipment([]packet.Packet{&packet.AddActor{
		EntityUniqueID: e.UniqueID(), EntityRuntimeID: e.RuntimeID(), EntityType: m.m.Type(),
		Position: e.Position(), Velocity: mglVec(m.m.Body().Vel),
		Pitch: pitch, Yaw: yaw, HeadYaw: head, BodyYaw: body,
		Attributes: attrs, EntityMetadata: md, EntityLinks: m.rideLinks(e),
		EntityProperties: m.spawnProperties(),
	}})
	if m.wither != nil {
		// BDS 1.26.70 follows a wither's AddActor with its whole actor data again (recorded).
		// Without it a client that gets the wither back, after it left the client's range,
		// plays the charge-up again (shield and spin, reported in game): the client starts
		// a new wither charging and the spawning frames in the AddActor alone do not stop it.
		// Whether BDS does this for every mob was not recorded.
		pks = append(pks, &packet.SetActorData{EntityRuntimeID: e.RuntimeID(), EntityMetadata: md})
	}
	return pks
}

// movePacket sends its move with BDS's actor movement sync, head yaw included.
func (m *Mob) movePacket(e *world.Entity) packet.Packet {
	m.moves.update(e, mglVec(m.m.Body().Vel))
	return nil
}

// sendTeleport tells the mob's viewers it teleported, as BDS does with a
// MoveActorAbsolute marked as a teleport: the client snaps it there with its rotation, body
// included, instead of walking it over. The delta sync starts again from there. It is sent
// only when the place or rotation changed, so a mob held in place (a sleeping villager is
// teleported every tick) costs nothing.
func (m *Mob) sendTeleport(e *world.Entity) {
	pos, rot := e.Position(), e.Rotation()
	if pos == m.moves.pos && rotationByte(rot.Pitch) == rotationByte(m.moves.rot.Pitch) &&
		rotationByte(rot.Yaw) == rotationByte(m.moves.rot.Yaw) && rotationByte(rot.HeadYaw) == rotationByte(m.moves.rot.HeadYaw) {
		return
	}
	m.moves.pos, m.moves.rot, m.moves.ground = pos, rot, e.OnGround()
	flags := byte(packet.MoveFlagTeleport)
	if e.OnGround() {
		flags |= packet.MoveFlagOnGround
	}
	pk := &packet.MoveActorAbsolute{EntityRuntimeID: e.RuntimeID(), Flags: flags, Position: pos, Rotation: mgl32.Vec3{rot.Pitch, rot.Yaw, rot.HeadYaw}}
	e.EachSeer(func(p *world.Entity) { p.SendTo(pk) })
}

// FlagsChanged sends the keys of the mob's actor data that changed since viewers were last
// sent it, as BDS does (recorded on 1.26.70: after the AddActor, a wither's updates carry only
// its flags and its charge-up count). Spawning frames is shown in the AddActor only.
func (m *Mob) FlagsChanged(*mob.Mob) {
	if m.entity == nil || m.entity.Region() == nil {
		return
	}
	if m.mdScratch == nil {
		m.mdScratch = make(protocol.EntityMetadata, 16)
	}
	md := m.mdScratch
	clear(md)
	m.fillMetadata(md)
	delete(md, protocol.EntityDataKeySpawningFrames)
	if m.sentData == nil {
		m.sentData = protocol.EntityMetadata{}
	}
	// changed goes out in a packet, so it is made only when something changed.
	var changed protocol.EntityMetadata
	for k, v := range md {
		if old, ok := m.sentData[k]; !ok || !sameData(old, v) {
			if changed == nil {
				changed = protocol.EntityMetadata{}
			}
			changed[k] = v
			m.sentData[k] = v
		}
	}
	if len(changed) > 0 {
		m.entity.Send(actorData(m.entity.RuntimeID(), changed))
	}
}

// shownData is the mob's whole actor data for an AddActor. The first one is also what later
// changes are compared with; a later viewer's must not reset it, or earlier viewers would
// miss a change made since the last update.
func (m *Mob) shownData() protocol.EntityMetadata {
	md := m.metadata()
	if m.sentData == nil {
		m.sentData = maps.Clone(md)
	}
	return md
}

// sameData reports whether two actor data values are equal; values that cannot be compared
// with == (NBT maps, lists) are compared deeply.
func sameData(a, b any) bool {
	if a == nil || b == nil || !reflect.TypeOf(a).Comparable() || !reflect.TypeOf(b).Comparable() {
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// dataWireValue is an actor data value as the client reads its key: the colours are bytes
// (BDS's Color and Color2), which a client given an int drops, so a tamed wolf showed no
// collar.
func dataWireValue(key uint32, v any) any {
	if n, ok := v.(int32); ok && (key == protocol.EntityDataKeyColorIndex || key == protocol.EntityDataKeyColorTwoIndex) {
		return uint8(n) //nolint:gosec // colours are 0 to 15
	}
	return v
}
