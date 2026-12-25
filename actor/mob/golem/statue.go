package golem

import (
	"maps"

	"github.com/helix-bedrock/helix-data/entityname"
	"github.com/helix-bedrock/world/cube"
	"github.com/helix-bedrock/world/nbtkey"
)

// What a copper golem's statue plays and the events between it and its golem. A fully oxidized
// golem places the statue block and sends it EventSerialize; the statue takes it in and tells it
// EventSerialized, or EventSerializeFailed when it holds one already. A golem let out again hears
// EventReleased.
const (
	// SoundPose is the sound of a pose turned.
	SoundPose = "activate"
	// EventSerialize is what a golem sends the statue it placed.
	EventSerialize = "minecraft:serialize_entity"
	// EventSerialized tells the golem it is in the statue.
	EventSerialized = "minecraft:serialize_entity_succeeded"
	// EventSerializeFailed tells the golem the statue is taken.
	EventSerializeFailed = "minecraft:serialize_entity_failed"
	// EventReleased is a golem's event when its statue lets it out.
	EventReleased = "minecraft:from_serialized_entity"

	// Poses is how many poses a statue has.
	Poses = 4

	tagActor = "Actor"
	tagPose  = "Pose"
	tagID    = "ActorIdentifier"
	tagData  = "SaveData"
)

// Statue is what a copper golem statue keeps: its pose and the golem inside, if one turned into it.
type Statue struct {
	// Pose is its pose, 0 to Poses-1.
	Pose int32
	// Actor is the save of the golem inside, nil for none.
	Actor map[string]any
	// saved is the rest of its save, kept as it was.
	saved map[string]any
}

// LoadStatue is the statue of a save. A golem is kept only with both its type and its save.
func LoadStatue(saved map[string]any) Statue {
	s := Statue{saved: maps.Clone(saved)}
	if in, ok := saved[tagActor].(map[string]any); ok {
		if id, _ := in[tagID].(string); id != "" {
			s.Actor, _ = in[tagData].(map[string]any)
		}
	}
	s.Pose, _ = saved[tagPose].(int32)
	delete(s.saved, tagActor)
	delete(s.saved, tagPose)
	return s
}

// Save is the save of the statue at pos.
func (s *Statue) Save(pos cube.Pos) map[string]any {
	m := s.Network(pos)
	if s.Actor != nil {
		m[tagActor] = map[string]any{tagID: entityname.CopperGolem, tagData: s.Actor}
	}
	return m
}

// Network is what the client draws the statue at pos from: its pose.
func (s *Statue) Network(pos cube.Pos) map[string]any {
	m := maps.Clone(s.saved)
	if m == nil {
		m = map[string]any{nbtkey.IsMovable: uint8(1)}
	}
	m[nbtkey.ID] = nbtkey.BlockEntityCopperGolemStatue
	m[nbtkey.X], m[nbtkey.Y], m[nbtkey.Z] = int32(pos[0]), int32(pos[1]), int32(pos[2]) //nolint:gosec // block coordinates fit int32
	m[tagPose] = s.Pose
	return m
}

// NextPose is the pose a click turns the statue to.
func (s *Statue) NextPose() int32 { return (s.Pose + 1) % Poses }
