package player

import (
	"maps"

	"github.com/helix-bedrock/entity/behavior"
	"github.com/helix-bedrock/helix/game/item"
	"github.com/helix-bedrock/world/chunk"
	"github.com/helix-bedrock/world/nbtkey"
)

// structureIDs gives the entities of one placed structure their new unique IDs, as BDS: every
// saved ID gets one new ID, wherever the structure names it, so a copied rider sits in the
// copied vehicle and a copied lead is tied to the copied knot, never to the originals. An owned
// entity, such as a tamed animal, belongs to whoever placed the structure.
type structureIDs struct {
	s   *Host
	ids map[int64]int64
	// owner is who owned entities belong to in the copy (StructureLoad.Owner).
	owner int64
	// placed are the saved IDs of the structure's own entities.
	placed map[int64]bool
}

// newStructureIDs is the ID map for these saved entities, whose owned ones go to owner (zero: nobody).
func newStructureIDs(s *Host, entities []map[string]any, owner int64) *structureIDs {
	if owner == 0 {
		owner = int64(behavior.NoID)
	}
	m := &structureIDs{s: s, owner: owner, ids: make(map[int64]int64, len(entities)), placed: make(map[int64]bool, len(entities))}
	for _, e := range entities {
		if id, ok := e[nbtkey.UniqueID].(int64); ok {
			m.placed[id] = true
		}
	}
	return m
}

// of is the new ID for a saved one; none stays none. An ID of no entity in the structure gets
// one that belongs to nobody.
func (m *structureIDs) of(old int64) int64 {
	if old == int64(behavior.NoID) {
		return old
	}
	id, ok := m.ids[old]
	if !ok {
		id = m.s.newUniqueID()
		m.ids[old] = id
	}
	return id
}

// entity is a copy of a saved entity's data with its new IDs, and its own new ID. Riders that
// are not in the structure, such as players, leave no seat held in the copy.
func (m *structureIDs) entity(saved map[string]any) (data map[string]any, id int64) {
	data = maps.Clone(saved)
	if old, ok := saved[nbtkey.UniqueID].(int64); ok {
		id = m.of(old)
	} else {
		id = m.s.newUniqueID()
	}
	data[nbtkey.UniqueID] = id
	for _, key := range [...]string{mobKeyLeasher, mobKeyTarget, mobKeyCaptain} {
		if old, ok := saved[key].(int64); ok {
			data[key] = m.of(old)
		}
	}
	for _, key := range [...]string{mobKeyOwner, ownerIDTag, cloudTagOldOwner} {
		if old, ok := saved[key].(int64); ok && old != int64(behavior.NoID) {
			data[key] = m.owner
		}
	}
	links := []any{}
	for _, l := range item.Compounds(saved[linksTag]) {
		old, ok := l[linkEntityTag].(int64)
		if !ok || !m.placed[old] {
			continue
		}
		l = maps.Clone(l)
		l[linkEntityTag] = m.of(old)
		links = append(links, l)
	}
	if len(links) > 0 {
		data[linksTag] = links
	} else {
		delete(data, linksTag)
	}
	return data, id
}

// withUniqueID is a saved entity's data with its unique ID in it, which a chunk keeps beside the
// data for some types.
func withUniqueID(saved chunk.Entity) map[string]any {
	if _, ok := saved.Data[nbtkey.UniqueID].(int64); ok {
		return saved.Data
	}
	data := maps.Clone(saved.Data)
	data[nbtkey.UniqueID] = saved.ID
	return data
}
