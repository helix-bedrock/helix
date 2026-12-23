package player

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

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

// actorDefaults is the synched actor data every BDS 1.26.60 actor sends in its AddActor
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
		protocol.EntityDataKeyHeartbeatSoundEvent:              int32(615),
		protocol.EntityDataKeyFilteredName:                     "",
		protocol.EntityDataKeySeatThirdPersonCameraRadius:      float32(0),
		protocol.EntityDataKeySeatCameraRelaxDistanceSmoothing: float32(0),
		protocol.EntityDataKeyAimAssistPriorityPresetID:        int32(-1),
		protocol.EntityDataKeyAimAssistPriorityCategoryID:      int32(-1),
		protocol.EntityDataKeyAimAssistPriorityActorID:         int32(-1),
		protocol.EntityDataKeyArrowShooterID:                   int64(0),
		actorDataKeyNameplateDistance:                          float32(64),
	}
}

// actorDataKeyNameplateDistance is key 140, which BDS 1.26.60 sends as a float (64); the
// protocol library's name for 140 does not line up with it.
const actorDataKeyNameplateDistance = 140
