package player

import (
	"slices"
	"sort"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/protocol"
	"github.com/helix-bedrock/protocol/packet"
)

// Mob properties on the network and in saves. A client learns each mob type's client_sync
// properties from a SyncActorProperty on join; a mob's values then go by index into that
// list, ints, bools (0 or 1) and enums (the value's index) as integers and floats as floats,
// in AddActor and, when they change, SetActorData. The server makes the list, so the index
// is the property's place among its type's client_sync properties, in the definition's
// order. The save keeps every property by name under "properties".

// The SyncActorProperty tags.
const (
	propTagType       = "type"
	propTagProperties = "properties"
	propTagName       = "name"
	propTagMin        = "min"
	propTagMax        = "max"
	propTagEnum       = "enum"
)

// mobKeyProperties is a saved mob's properties.
const mobKeyProperties = "properties"

// propertySyncPackets are the SyncActorProperty packets of every mob type with client_sync
// properties, by type name.
func (s *Host) propertySyncPackets() []packet.Packet {
	var out []packet.Packet
	types := s.reg.EntityTypes.All()
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	for _, name := range names {
		def, ok := s.mobs.Definition(name)
		if !ok {
			continue
		}
		var list []any
		for _, p := range def.Description.Properties {
			if p.ClientSync {
				list = append(list, propertyTag(p))
			}
		}
		if len(list) > 0 {
			out = append(out, &packet.SyncActorProperty{PropertyData: map[string]any{propTagType: name, propTagProperties: list}})
		}
	}
	return out
}

// propertyTag is one property as SyncActorProperty lists it.
func propertyTag(p definition.Property) map[string]any {
	m := map[string]any{propTagName: p.Name, propTagType: int32(p.Type)}
	switch p.Type {
	case definition.PropertyInt:
		m[propTagMin], m[propTagMax] = int32(p.Min), int32(p.Max)
	case definition.PropertyFloat:
		m[propTagMin], m[propTagMax] = p.Min, p.Max
	case definition.PropertyEnum:
		enum := make([]any, len(p.Values))
		for i, v := range p.Values {
			enum[i] = v
		}
		m[propTagEnum] = enum
	}
	return m
}

// entityProperties are the mob's client_sync property values as the network sends them.
func (m *Mob) entityProperties() protocol.EntityProperties {
	var out protocol.EntityProperties
	defs, vals := m.m.Properties()
	var i uint32
	for k, p := range defs {
		if !p.ClientSync {
			continue
		}
		if k < len(vals) {
			v := vals[k]
			switch p.Type {
			case definition.PropertyFloat:
				out.FloatProperties = append(out.FloatProperties, protocol.FloatEntityProperty{Index: i, Value: v.Number})
			case definition.PropertyEnum:
				out.IntegerProperties = append(out.IntegerProperties, protocol.IntegerEntityProperty{Index: i, Value: int32(max(slices.Index(p.Values, v.String), 0))}) //nolint:gosec // few values
			default:
				out.IntegerProperties = append(out.IntegerProperties, protocol.IntegerEntityProperty{Index: i, Value: int32(v.Number)})
			}
		}
		i++
	}
	return out
}

// spawnProperties are the property values an AddActor carries; they are what viewers
// were last sent.
func (m *Mob) spawnProperties() protocol.EntityProperties {
	_, vals := m.m.Properties()
	m.sentProps = append(m.sentProps[:0], vals...)
	return m.entityProperties()
}

// propertyHoldTicks is how long a despawning mob stays after a property change was sent.
const propertyHoldTicks = 3

// syncProperties sends the mob's property values when any changed. Runs: the mob's apply,
// each tick; it allocates only when something changed.
func (m *Mob) syncProperties() {
	_, vals := m.m.Properties()
	if slices.Equal(vals, m.sentProps) {
		return
	}
	m.sentProps = append(m.sentProps[:0], vals...)
	// A mob that leaves right after a property changed (a creaking set to crumbling, then
	// despawned) stays a moment, so the client sees the change and plays what it shows for it.
	m.holdRemoval = propertyHoldTicks
	m.entity.Send(&packet.SetActorData{EntityRuntimeID: m.entity.RuntimeID(), EntityMetadata: protocol.EntityMetadata{}, EntityProperties: m.entityProperties()})
}

// saveProperties writes the mob's properties by name.
func (o *Mob) saveProperties(data map[string]any) {
	defs, vals := o.m.Properties()
	if len(vals) == 0 {
		return
	}
	out := make(map[string]any, len(defs))
	for k, p := range defs {
		if k >= len(vals) {
			break
		}
		v := vals[k]
		switch p.Type {
		case definition.PropertyEnum:
			out[p.Name] = v.String
		case definition.PropertyFloat:
			out[p.Name] = v.Number
		case definition.PropertyBool:
			out[p.Name] = boolByte(v.Number != 0)
		default:
			out[p.Name] = int32(v.Number)
		}
	}
	data[mobKeyProperties] = out
}

// loadProperties sets the saved properties back.
func (o *Mob) loadProperties(data map[string]any) {
	saved, _ := data[mobKeyProperties].(map[string]any)
	for name, raw := range saved {
		var v definition.Value
		switch x := raw.(type) {
		case string:
			v = definition.Value{String: x, IsString: true}
		case float32:
			v = definition.Value{Number: x}
		case uint8:
			v = definition.Value{Number: float32(x)}
		case int32:
			v = definition.Value{Number: float32(x)}
		default:
			continue
		}
		o.m.SetProperty(name, v)
	}
}
