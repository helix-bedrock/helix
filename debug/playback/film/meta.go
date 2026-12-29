package film

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/helix-bedrock/protocol"
)

// Entity is an entity that came or changed.
type Entity struct {
	// ID tells the entities of a film apart; it is the unique ID they had.
	ID int64 `nbt:"id"`
	// Saved is the entity as it is saved, when it came or something about it changed that Meta does not tell, such as
	// its armour; else empty, and the entity is the one shown before.
	Saved map[string]any `nbt:"saved"`
	// At is where it is, Turned its pitch, yaw and head yaw.
	At     []float32 `nbt:"at"`
	Turned []float32 `nbt:"turned"`
	// Meta are the values of its metadata that changed.
	Meta []Meta `nbt:"meta"`
}

// Meta is one value of an entity's metadata.
type Meta struct {
	Key int32 `nbt:"k"`
	// Value holds one entry under its kind: NBT has no places and vectors of its own.
	Value map[string]any `nbt:"v"`
}

// The kinds of a Meta's value that NBT cannot tell apart by itself; kindPlain are all others.
const (
	kindPlain  = "plain"
	kindPlace  = "place"
	kindVector = "vector"
)

// MetaOf is the metadata value v of key as a film keeps it.
func MetaOf(key uint32, v any) Meta {
	m := Meta{Key: int32(key)} //nolint:gosec // the keys are small
	switch v := v.(type) {
	case protocol.BlockPos:
		m.Value = map[string]any{kindPlace: []int32{v[0], v[1], v[2]}}
	case mgl32.Vec3:
		m.Value = map[string]any{kindVector: []float32{v[0], v[1], v[2]}}
	default:
		m.Value = map[string]any{kindPlain: v}
	}
	return m
}

// Get returns the key and value of m as the client gets them.
func (m Meta) Get() (key uint32, v any, err error) {
	key = uint32(m.Key) //nolint:gosec // written from one
	switch v := m.Value[kindPlain].(type) {
	case byte, int16, int32, int64, float32, string, map[string]any:
		return key, v, nil
	}
	if at, ok := three[int32](m.Value[kindPlace]); ok {
		return key, protocol.BlockPos(at), nil
	}
	if at, ok := three[float32](m.Value[kindVector]); ok {
		return key, mgl32.Vec3(at), nil
	}
	return 0, nil, fmt.Errorf("%w: metadata %d", ErrBroken, m.Key)
}

// three reads three numbers out of a list as NBT gives it back.
func three[T int32 | float32](v any) (out [3]T, ok bool) {
	switch v := v.(type) {
	case []T:
		if len(v) != len(out) {
			return out, false
		}
		copy(out[:], v)
		return out, true
	case []any:
		if len(v) != len(out) {
			return out, false
		}
		for i := range v {
			if out[i], ok = v[i].(T); !ok {
				return out, false
			}
		}
		return out, true
	}
	return out, false
}
