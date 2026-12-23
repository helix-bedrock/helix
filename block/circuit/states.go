package circuit

import (
	"maps"

	"github.com/helix-bedrock/helix-data/statename"
	"github.com/helix-bedrock/helix/game/direction"
	"github.com/helix-bedrock/redstone"
	"github.com/helix-bedrock/world/cube"
)

// withEntry is one answer of with: block with key set to v is id.
type withEntry struct {
	key string
	v   any
	id  uint32
}

// maxWiths is how many answers with keeps for one block state: far more than any
// block's circuit code asks for.
const maxWiths = 32

// With returns block with one state changed. The registry never changes, so each answer
// is looked up once and kept with the block state; a value of any type but the ones block
// states hold is looked up every time.
func (t *Ticker) With(block uint32, key string, v any) uint32 {
	switch v.(type) {
	case uint8, int32, string, bool:
	default:
		return t.LookupWith(block, key, v)
	}
	if int(block) >= len(t.withs) {
		return t.LookupWith(block, key, v)
	}
	slot := &t.withs[block]
	old := slot.Load()
	if old != nil {
		for _, e := range *old {
			if e.key == key && e.v == v {
				return e.id
			}
		}
	}
	id := t.LookupWith(block, key, v)
	for old == nil || len(*old) < maxWiths {
		var next []withEntry
		if old != nil {
			next = append(next, *old...)
		}
		next = append(next, withEntry{key: key, v: v, id: id})
		if slot.CompareAndSwap(old, &next) {
			break
		}
		old = slot.Load()
	}
	return id
}

// LookupWith is With through the registry.
func (t *Ticker) LookupWith(block uint32, key string, v any) uint32 {
	states := t.blocks.States(block)
	if _, ok := states[key]; !ok {
		return block
	}
	next := maps.Clone(states)
	next[key] = v
	if id, ok := t.blocks.StateID(t.blocks.Name(block), next); ok {
		return id
	}
	return block
}

// named returns the state of the block called name with block's states.
func (t *Ticker) named(name string, block uint32) uint32 {
	if id, ok := t.blocks.StateID(name, t.blocks.States(block)); ok {
		return id
	}
	return block
}

// toPos and fromPos change between the engine's positions and the library's.
func toPos(p cube.Pos) redstone.Pos {
	return redstone.Pos{X: int32(p[0]), Y: int32(p[1]), Z: int32(p[2])} //nolint:gosec // block positions fit
}

func fromPos(p redstone.Pos) cube.Pos { return cube.Pos{int(p.X), int(p.Y), int(p.Z)} }

// TorchFace is BDS's component direction of a torch: the side its holder is on,
// down for the floor.
func TorchFace(states map[string]any) redstone.Face {
	v, _ := states[statename.TorchFacingDirection].(string)
	if c, ok := direction.Parse(v); ok {
		return redstone.Face(c.Face()) //nolint:gosec // both number the six faces alike
	}
	return redstone.Down
}

// facingOf is the way a block faces, from the state of the two that it has.
func facingOf(states map[string]any) redstone.Face {
	if face, ok := states[statename.FacingDirection].(int32); ok {
		return redstone.Face(face) //nolint:gosec // 0 to 5
	}
	return cardinalFace(states)
}

// cardinalFace is the face of a cardinal direction state.
func cardinalFace(states map[string]any) redstone.Face {
	v, _ := states[statename.CardinalDirection].(string)
	if c, ok := direction.Parse(v); ok {
		return redstone.Face(c.Face()) //nolint:gosec // both number the six faces alike
	}
	return redstone.North
}

// LeverFace is the side a lever's holder is on.
func LeverFace(states map[string]any) redstone.Face {
	v, _ := states[statename.LeverDirection].(string)
	if c, ok := direction.Parse(v); ok {
		return redstone.Face(c.Opposite().Face()) //nolint:gosec // both number the six faces alike
	}
	if v == statename.ValueUpNorthSouth || v == statename.ValueUpEastWest {
		return redstone.Down
	}
	return redstone.Up
}

// faceFromIndex is a facing_direction value as a face.
func faceFromIndex(i int32) redstone.Face {
	if i < 0 || i >= int32(redstone.NoFace) {
		return redstone.Down
	}
	return redstone.Face(i) //nolint:gosec // checked above
}

// intState reads a whole number state, 0 if it is missing.
func intState(states map[string]any, key string) int32 {
	v, _ := states[key].(int32)
	return v
}

// bitState reads a bit state, false if it is missing.
func bitState(states map[string]any, key string) bool {
	v, _ := states[key].(uint8)
	return v != 0
}

// onOff is the strength of something on or off.
func onOff(on bool) int32 {
	if on {
		return fullPower
	}
	return 0
}

// flag is a bit state's value.
func flag(on bool) uint8 {
	if on {
		return 1
	}
	return 0
}

// choose returns a if c, else b.
func choose(c bool, a, b string) string {
	if c {
		return a
	}
	return b
}
