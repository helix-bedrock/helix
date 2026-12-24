package player

import (
	"math"
	"slices"
	"sort"

	"github.com/helix-bedrock/entity/definition"
	"github.com/helix-bedrock/helix/internal/nbtnum"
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

// syncProperties sends the mob's property values when any changed. Runs: the mob's apply,
// each tick; it allocates only when something changed.
func (m *Mob) syncProperties() {
	_, vals := m.m.Properties()
	if slices.Equal(vals, m.sentProps) {
		return
	}
	m.sentProps = append(m.sentProps[:0], vals...)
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
			out[p.Name] = nbtnum.Bool(v.Number != 0)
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

// attrJumpStrengthName is a horse's jump strength attribute.
const attrJumpStrengthName = "minecraft:horse.jump_strength"

// mobAttrs are the mob attributes clients act on: the speed and jump strength a rider's
// client steers a horse by, and the health and max health (an iron golem's cracks are drawn
// from its health, so every change is sent). A mob's components can be read after it
// was first shown (a mob loaded with its chunk is sent before its first tick), so a change
// is sent on, as BDS sends an actor's dirty attributes with UpdateAttributes.
type mobAttrs struct {
	speed, health, maxHealth, jump, jumpMax float32
	hasJump                                 bool
}

// currentAttrs reads the mob's attributes now.
func (m *Mob) currentAttrs() mobAttrs {
	a := mobAttrs{speed: m.m.MovementSpeed(), health: m.m.HealthValue(), maxHealth: m.m.MaxHealth()}
	a.jump, a.jumpMax, a.hasJump = m.m.JumpStrength()
	return a
}

// syncAttrs sends viewers the attributes that changed since they were last sent, and the
// body armour when what the mob shows there changed (a loaded horse's armour is found only
// once its equip slots are read). Runs: the mob's apply, each tick; it allocates only when
// something changed.
func (m *Mob) syncAttrs() {
	if b := m.bodyItem(); b.Name != m.sentBody.Name || b.Meta != m.sentBody.Meta || b.Damage() != m.sentBody.Damage() {
		m.sentBody = b
		m.entity.Send(m.armourPacket())
	}
	a := m.currentAttrs()
	was := m.sentAttrs
	if m.m.DragonPodiumDeath() {
		// As BDS, clients learn of this death from its actor event alone, which starts the
		// animation they rise the dragon with; the health attribute is for /kill's.
		a.health = was.health
	}
	if a == was {
		return
	}
	m.sentAttrs = a
	var attrs []protocol.Attribute
	if a.speed != was.speed {
		attrs = append(attrs, mobAttribute(attrMovementName, a.speed, math.MaxFloat32))
	}
	if a.health != was.health || a.maxHealth != was.maxHealth {
		attrs = append(attrs, mobAttribute(attrHealthName, m.m.HealthValue(), a.maxHealth))
	}
	if a.hasJump && (a.jump != was.jump || a.jumpMax != was.jumpMax || !was.hasJump) {
		attrs = append(attrs, mobAttribute(attrJumpStrengthName, a.jump, max(a.jumpMax, a.jump)))
	}
	if len(attrs) == 0 {
		return
	}
	m.entity.Send(&packet.UpdateAttributes{EntityRuntimeID: m.entity.RuntimeID(), Attributes: attrs})
}

// mobAttribute is one attribute of an UpdateAttributes, its default its value.
func mobAttribute(name string, v, mx float32) protocol.Attribute {
	return protocol.Attribute{
		AttributeValue: protocol.AttributeValue{Name: name, Value: v, Max: mx},
		DefaultMax:     mx, Default: v,
	}
}
