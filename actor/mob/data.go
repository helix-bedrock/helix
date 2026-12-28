package mob

import (
	"reflect"

	"github.com/helix-bedrock/entity/state"
	"github.com/helix-bedrock/protocol"
)

// DataValue is one entry of the mob's synched actor data that its components wrote
// (variant, mark variant, colour, fuse time, skin ID, ambient sound timing): Value is an
// int32, float32 or string, as the client reads that key.
type DataValue struct {
	Key   int
	Value any
}

// ActorData is the actor data the mob's components wrote, in the order first written. The
// engine sends it with the mob's flags. Runs: the mob's region, outside its think.
func (m *Mob) ActorData() []DataValue { return m.data }

// setData writes a key and marks the actor data changed when the value is new.
func (m *Mob) setData(key int, v any) {
	for i := range m.data {
		if m.data[i].Key == key {
			if m.data[i].Value == v {
				return
			}
			m.data[i].Value = v
			m.flagsChanged()
			return
		}
	}
	m.data = append(m.data, DataValue{Key: key, Value: v})
	m.flagsChanged()
}

// SetIntData, SetFloatData and SetStringData are state.DataMob: the components' actor data.
func (s stateMob) SetIntData(key int, v int32) {
	for i, d := range s.savedInts {
		if d.Key == key {
			// A saved or inherited value (a dyed collar, a kit's coat) wins over the
			// component's once.
			v, _ = d.Value.(int32)
			s.savedInts = append(s.savedInts[:i], s.savedInts[i+1:]...)
			break
		}
	}
	s.setData(key, v)
}

// RestoreIntData is a colour (state.DataColor), variant or mark variant a save holds or a
// baby inherits: it wins over the component's value when the mob's components are first
// read, as BDS sets the actor data after the definition. Runs: before the mob's first
// tick, or its region outside its think.
func (m *Mob) RestoreIntData(key int, v int32) {
	for i := range m.savedInts {
		if m.savedInts[i].Key == key {
			m.savedInts[i].Value = v
			m.setData(key, v)
			return
		}
	}
	m.savedInts = append(m.savedInts, DataValue{Key: key, Value: v})
	m.setData(key, v)
}

// lookupInt is the int actor data at key; ok is false when unset.
func (m *Mob) lookupInt(key int) (int32, bool) {
	for _, d := range m.data {
		if v, ok := d.Value.(int32); ok && d.Key == key {
			return v, true
		}
	}
	return 0, false
}
func (s stateMob) SetFloatData(key int, v float32) { s.setData(key, v) }
func (s stateMob) SetStringData(key int, v string) { s.setData(key, v) }

var _ state.DataMob = stateMob{}

// SameData reports whether two actor data values are equal; values that cannot be compared
// with == (NBT maps, lists) are compared deeply.
func SameData(a, b any) bool {
	if a == nil || b == nil || !reflect.TypeOf(a).Comparable() || !reflect.TypeOf(b).Comparable() {
		return reflect.DeepEqual(a, b)
	}
	return a == b
}

// DataWireValue is an actor data value as the client reads its key: the colours are bytes
// (BDS's Color and Color2), which a client given an int drops, so a tamed wolf showed no
// collar.
func DataWireValue(key uint32, v any) any {
	if n, ok := v.(int32); ok && (key == protocol.EntityDataKeyColorIndex || key == protocol.EntityDataKeyColorTwoIndex) {
		return uint8(n) //nolint:gosec // colours are 0 to 15
	}
	return v
}
