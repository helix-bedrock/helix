package player

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// These are the one place the engine writes an entity's data and events, so a protocol
// change to those packets is made here.

// ambientSound is the event of the sound an actor makes now and then, unless its type has another.
const ambientSound = "ambient"

// actorData is a change of an entity's data (flags, name, fuse...), BDS's SetActorData.
func actorData(runtimeID uint64, meta protocol.EntityMetadata) *packet.SetActorData {
	return &packet.SetActorData{EntityRuntimeID: runtimeID, EntityMetadata: meta}
}

// actorEvent is something an entity does that clients show, BDS's ActorEvent.
func actorEvent(runtimeID uint64, event uint8) *packet.ActorEvent {
	return &packet.ActorEvent{EntityRuntimeID: runtimeID, EventType: event}
}

// actorEventData is an ActorEvent with its data.
func actorEventData(runtimeID uint64, event uint8, data int32) *packet.ActorEvent {
	return &packet.ActorEvent{EntityRuntimeID: runtimeID, EventType: event, EventData: data}
}

// actorDataAt is a SetActorData stamped with the entity's tick, as BDS sends a player's
// flags.
func actorDataAt(runtimeID uint64, meta protocol.EntityMetadata, tick uint64) *packet.SetActorData {
	return &packet.SetActorData{EntityRuntimeID: runtimeID, EntityMetadata: meta, Tick: tick}
}

// actorDefaults is the synched actor data every BDS 1.26.70 actor sends in its AddActor
// before its own values, as captured from BDS's AddActor of an area_effect_cloud. The
// vanilla client reads some of these even for entities that never change them: without
// them it draws a lingering cloud's particles unlike BDS. Keys with no name in the
// protocol library are given by number. A new map each call, for the caller to add to.
func actorDefaults() protocol.EntityMetadata {
	return protocol.EntityMetadata{
		protocol.EntityDataKeyStructuralIntegrity:              int32(1),
		protocol.EntityDataKeyVariant:                          int32(0),
		protocol.EntityDataKeyColorIndex:                       byte(0),
		protocol.EntityDataKeyName:                             "",
		protocol.EntityDataKeyOwner:                            int64(-1),
		protocol.EntityDataKeyAirSupply:                        int16(300),
		protocol.EntityDataKeyChargeAmount:                     byte(0),
		protocol.EntityDataKeyLeashHolder:                      int64(0),
		protocol.EntityDataKeyScale:                            float32(1),
		protocol.EntityDataKeyHasNPC:                           byte(0),
		protocol.EntityDataKeyAirSupplyMax:                     int16(300),
		protocol.EntityDataKeyMarkVariant:                      int32(0),
		protocol.EntityDataKeyContainerType:                    byte(0),
		protocol.EntityDataKeyContainerSize:                    int32(0),
		protocol.EntityDataKeyContainerStrengthModifier:        int32(0),
		protocol.EntityDataKeyWidth:                            float32(playerWidth),
		protocol.EntityDataKeyHeight:                           float32(playerHeight),
		protocol.EntityDataKeyFuseTime:                         int32(-1),
		protocol.EntityDataKeySeatOffset:                       mgl32.Vec3{},
		protocol.EntityDataKeySeatLockPassengerRotation:        byte(0),
		protocol.EntityDataKeySeatLockPassengerRotationDegrees: float32(0),
		protocol.EntityDataKeySeatRotationOffset:               byte(0),
		protocol.EntityDataKeySeatRotationOffsetDegrees:        float32(0),
		protocol.EntityDataKeyHasCommandBlock:                  byte(0),
		protocol.EntityDataKeyCommandName:                      "",
		protocol.EntityDataKeyLastCommandOutput:                "",
		protocol.EntityDataKeyTrackCommandOutput:               byte(1),
		protocol.EntityDataKeyControllingSeatIndex:             byte(0),
		protocol.EntityDataKeyStrength:                         int32(0),
		protocol.EntityDataKeyStrengthMax:                      int32(0),
		protocol.EntityDataKeyDataSpellCastingColor:            int32(0),
		protocol.EntityDataKeyDataLifetimeTicks:                int32(-1),
		protocol.EntityDataKeyAlwaysShowNameTag:                byte(255),
		protocol.EntityDataKeyColorTwoIndex:                    byte(0),
		protocol.EntityDataKeyFlagsTwo:                         int64(math.MinInt64),
		protocol.EntityDataKeyTradeTier:                        int32(0),
		protocol.EntityDataKeyMaxTradeTier:                     int32(0),
		protocol.EntityDataKeyTradeExperience:                  int32(0),
		protocol.EntityDataKeySkinID:                           int32(0),
		protocol.EntityDataKeyCommandBlockTickDelay:            int32(3),
		protocol.EntityDataKeyCommandBlockExecuteOnFirstTick:   byte(1),
		protocol.EntityDataKeyAmbientSoundInterval:             float32(8),
		protocol.EntityDataKeyAmbientSoundIntervalRange:        float32(16),
		protocol.EntityDataKeyAmbientSoundEventName:            ambientSound,
		protocol.EntityDataKeyFallDamageMultiplier:             float32(1),
		protocol.EntityDataKeyLowTierCuredTradeDiscount:        int32(0),
		protocol.EntityDataKeyHighTierCuredTradeDiscount:       int32(0),
		protocol.EntityDataKeyNearbyCuredTradeDiscount:         int32(0),
		protocol.EntityDataKeyNearbyCuredDiscountTimeStamp:     int32(0),
		protocol.EntityDataKeyHitBox:                           map[string]any{},
		protocol.EntityDataKeyIsBuoyant:                        byte(0),
		protocol.EntityDataKeyFreezingEffectStrength:           float32(0),
		protocol.EntityDataKeyMovementSoundDistanceOffset:      float32(1),
		protocol.EntityDataKeyHeartbeatIntervalTicks:           int32(20),
		protocol.EntityDataKeyHeartbeatSoundEvent:              noHeartbeatSound,
		protocol.EntityDataKeyFilteredName:                     "",
		protocol.EntityDataKeySeatThirdPersonCameraRadius:      float32(0),
		protocol.EntityDataKeySeatCameraRelaxDistanceSmoothing: float32(0),
		protocol.EntityDataKeyAimAssistPriorityPresetID:        int32(-1),
		protocol.EntityDataKeyAimAssistPriorityCategoryID:      int32(-1),
		protocol.EntityDataKeyAimAssistPriorityActorID:         int32(-1),
		protocol.EntityDataKeyArrowShooterID:                   int64(0),
		actorDataKeyNameplateDistance:                          float32(64),
		protocol.EntityDataKeyReserved139:                      byte(0),
	}
}

// actorDataKeyNameplateDistance is key 140, which BDS 1.26.60 sends as a float (64); the
// protocol library's name for 140 does not line up with it.
const actorDataKeyNameplateDistance = 140

// livingDefaults is actorDefaults of a mob: what every living actor has more, and no name tag
// that always shows.
func livingDefaults() protocol.EntityMetadata {
	md := actorDefaults()
	md[protocol.EntityDataKeyJumpDuration] = byte(0)
	md[protocol.EntityDataKeyEatingCounter] = int32(0)
	md[protocol.EntityDataKeyAlwaysShowNameTag] = byte(0)
	return md
}

// noHeartbeatSound is the heartbeat sound of an actor without one.
var noHeartbeatSound = func() int32 {
	n, _ := packet.SoundEventNumber(packet.SoundEventUndefined)
	return int32(n) //nolint:gosec // the sounds are some hundreds
}()

// RunEvent runs the event of the mob's own file on it, as /event entity does: its groups are
// removed and added and its triggers run. It reports false when the mob's file has no such
// event, the event is already running on the mob, or a listener vetoed it; an event whose
// own filter fails still ran and reports true. Runs: the mob's region.
func (m *Mob) RunEvent(event string) bool {
	if event == "" {
		return false
	}
	return m.m.RunEvent(event)
}

// RunEntityEvent runs the event on a target as BDS's /event entity does and gives the
// target's entity type, such as minecraft:cow, which the command's messages list. Mobs run
// their entity file's event. A player reports true for an event of the player's entity file
// (its raid omen events) and is not changed, as Helix has no raids yet; other entities have
// no events and report false. A mob of another region runs it at its next tick, and is answered
// for by whether its file has the event.
func RunEntityEvent(t command.Target, event string) (entityType string, ran bool) {
	switch t := t.(type) {
	case *Player:
		_, ok := t.s.playerEvents[event]
		return entityname.Player, ok
	case EntityTarget:
		if d := t.detail(); d != nil {
			ran = d.def != nil && d.def.Events[event] != nil
			if ran {
				RunOnTarget(t, func(t command.Target) { RunEntityEvent(t, event) })
			}
			return d.typ, ran
		}
		if m, ok := t.e.Owner().(*Mob); ok {
			return m.Type(), m.RunEvent(event)
		}
		return t.entityType(), false
	}
	return "", false
}

// definitionEvents reads the names of the events in an entity file, nil when it has none or
// cannot be read.
func definitionEvents(def json.RawMessage) map[string]struct{} {
	var f struct {
		Entity struct {
			Events map[string]json.RawMessage `json:"events"`
		} `json:"minecraft:entity"`
	}
	if len(def) == 0 || json.Unmarshal(def, &f) != nil || len(f.Entity.Events) == 0 {
		return nil
	}
	events := make(map[string]struct{}, len(f.Entity.Events))
	for name := range f.Entity.Events {
		events[name] = struct{}{}
	}
	return events
}

const (
	// KeyDefinitions is the saved key of an actor's group stack.
	KeyDefinitions = "definitions"
	// groupAdded stands before the actor's own definition and each group added in that stack, groupRemoved before a
	// group taken off.
	groupAdded   = "+"
	groupRemoved = "-"
)

// stackData is the group stack of an actor of type id as BDS saves it: the actor's own definition, then
// each step in order.
func stackData(id string, stack []definition.StackEntry) []any {
	defs := make([]any, 0, len(stack)+1)
	defs = append(defs, groupAdded+id)
	for _, e := range stack {
		sign := groupRemoved
		if e.Added {
			sign = groupAdded
		}
		defs = append(defs, sign+e.Group)
	}
	return defs
}

// savedStack is what stackData wrote, without the actor's own definition. Anything that is not a list
// of strings, and entries too short to name a group, are skipped.
func savedStack(saved any) []definition.StackEntry {
	defs, _ := saved.([]any)
	var stack []definition.StackEntry
	for i, d := range defs {
		s, ok := d.(string)
		if !ok || i == 0 || len(s) <= len(groupAdded) {
			continue
		}
		stack = append(stack, definition.StackEntry{Group: s[len(groupAdded):], Added: strings.HasPrefix(s, groupAdded)})
	}
	return stack
}
