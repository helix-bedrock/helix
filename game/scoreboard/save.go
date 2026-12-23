package scoreboard

import (
	"fmt"
	"slices"

	"github.com/helix-bedrock/protocol/nbt"
)

// The tags of the "scoreboard" level key, as BDS writes them.
const (
	// tagObjectives is the list of objectives.
	tagObjectives = "Objectives"
	// tagName is an objective's name, or a display slot's name.
	tagName = "Name"
	// tagDisplayName is an objective's display name.
	tagDisplayName = "DisplayName"
	// tagCriteria is an objective's criteria name.
	tagCriteria = "Criteria"
	// tagScores is an objective's list of scores.
	tagScores = "Scores"
	// tagScore is one score's value.
	tagScore = "Score"
	// tagScoreboardID is an identity's number, in a score and in an entry.
	tagScoreboardID = "ScoreboardId"
	// tagDisplayObjectives is the list of display slots in use.
	tagDisplayObjectives = "DisplayObjectives"
	// tagObjectiveName is the objective a display slot shows.
	tagObjectiveName = "ObjectiveName"
	// tagSortOrder is a display slot's sort order.
	tagSortOrder = "SortOrder"
	// tagEntries is the list of identities.
	tagEntries = "Entries"
	// tagIdentityType is an identity's kind (IdentityType).
	tagIdentityType = "IdentityType"
	// tagPlayerID is a player identity's unique ID.
	tagPlayerID = "PlayerId"
	// tagEntityID is an entity identity's unique ID.
	tagEntityID = "EntityID"
	// tagFakePlayerName is a fake player identity's name.
	tagFakePlayerName = "FakePlayerName"
	// tagCriteriaList is the root list of criteria other than dummy: empty unless the world
	// file brought some, which are kept as BDS keeps them.
	tagCriteriaList = "Criteria"
	// tagReadOnly is a criteria's read-only flag.
	tagReadOnly = "ReadOnly"
	// tagRenderType is a criteria's render type.
	tagRenderType = "RenderType"
	// tagLastUniqueID is the last identity number given.
	tagLastUniqueID = "LastUniqueID"
)

// Load reads a board from the "scoreboard" level key's value; nil or empty is an empty
// board. Parts that are not readable are left out; the error says the value was not NBT.
func Load(value []byte) (*Board, error) {
	b := New()
	if len(value) == 0 {
		return b, nil
	}
	var m map[string]any
	if err := nbt.UnmarshalEncoding(value, &m, nbt.LittleEndian); err != nil {
		return b, fmt.Errorf("scoreboard: read: %w", err)
	}
	b.lastID = num(m[tagLastUniqueID])
	for _, e := range compounds(m[tagEntries]) {
		id := ID(num(e[tagScoreboardID]))
		k := Key{Type: IdentityType(num(e[tagIdentityType]))} //nolint:gosec // identity types are small
		switch k.Type {
		case Player:
			k.UniqueID = num(e[tagPlayerID])
		case Entity:
			k.UniqueID = num(e[tagEntityID])
		case FakePlayer:
			k.Name, _ = e[tagFakePlayerName].(string)
		default:
			continue
		}
		if _, dup := b.byKey[k]; dup || !validKey(k) {
			continue
		}
		b.identities[id] = k
		b.byKey[k] = id
		b.lastID = max(b.lastID, int64(id))
	}
	for _, c := range compounds(m[tagCriteriaList]) {
		cr := Criterion{RenderType: uint8(num(c[tagRenderType]))} //nolint:gosec // a byte
		cr.Name, _ = c[tagName].(string)
		cr.ReadOnly = num(c[tagReadOnly]) != 0
		if cr.Name == "" || cr.Name == Criteria || slices.ContainsFunc(b.criteria, func(x Criterion) bool { return x.Name == cr.Name }) {
			continue
		}
		b.criteria = append(b.criteria, cr)
	}
	for _, c := range compounds(m[tagObjectives]) {
		name, _ := c[tagName].(string)
		if name == "" || b.byName[name] != nil {
			continue
		}
		o := &objective{scores: map[ID]int32{}}
		o.Name = name
		o.DisplayName, _ = c[tagDisplayName].(string)
		o.Criteria, _ = c[tagCriteria].(string)
		if o.Criteria == "" {
			o.Criteria = Criteria
		}
		if _, known := b.criterionLocked(o.Criteria); !known {
			// BDS drops an objective whose criteria it does not know.
			continue
		}
		for _, s := range compounds(c[tagScores]) {
			id := ID(num(s[tagScoreboardID]))
			if _, ok := b.identities[id]; !ok {
				continue
			}
			if _, dup := o.scores[id]; !dup {
				o.order = append(o.order, id)
			}
			o.scores[id] = int32(num(s[tagScore])) //nolint:gosec // scores are 32-bit
		}
		b.objectives = append(b.objectives, o)
		b.byName[name] = o
	}
	for _, d := range compounds(m[tagDisplayObjectives]) {
		slot, _ := d[tagName].(string)
		name, _ := d[tagObjectiveName].(string)
		if b.byName[name] == nil {
			continue
		}
		b.display[Slot(slot)] = Display{Objective: name, Order: SortOrder(num(d[tagSortOrder]))} //nolint:gosec // 0 or 1
	}
	return b, nil
}

// Save is the board as the "scoreboard" level key's value, in BDS's layout. It clears the
// unsaved mark; Dirty says whether there is anything new to save.
func (b *Board) Save() ([]byte, error) {
	b.mu.Lock()
	m := b.encodeLocked()
	b.dirty = false
	b.mu.Unlock()
	v, err := nbt.MarshalEncoding(m, nbt.LittleEndian)
	if err != nil {
		b.mu.Lock()
		b.dirty = true
		b.mu.Unlock()
		return nil, fmt.Errorf("scoreboard: write: %w", err)
	}
	return v, nil
}

// Unsaved marks the board as changed again, for a caller whose store did not take what Save
// returned: the next save writes it whole.
func (b *Board) Unsaved() {
	b.mu.Lock()
	b.dirty = true
	b.mu.Unlock()
}

// Dirty reports whether the board changed since it was loaded or last saved.
func (b *Board) Dirty() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.dirty
}

// encodeLocked is the board as NBT.
func (b *Board) encodeLocked() map[string]any {
	objectives := make([]any, 0, len(b.objectives))
	for _, o := range b.objectives {
		scores := make([]any, 0, len(o.order))
		for _, id := range o.order {
			scores = append(scores, map[string]any{tagScore: o.scores[id], tagScoreboardID: int64(id)})
		}
		objectives = append(objectives, map[string]any{
			tagCriteria: o.Criteria, tagDisplayName: o.DisplayName, tagName: o.Name, tagScores: scores,
		})
	}
	displays := make([]any, 0, len(b.display))
	for _, s := range b.slotsLocked() {
		if d, ok := b.display[s]; ok {
			displays = append(displays, map[string]any{tagName: string(s), tagObjectiveName: d.Objective, tagSortOrder: uint8(d.Order)})
		}
	}
	criteria := make([]any, 0, len(b.criteria))
	for _, c := range b.criteria {
		criteria = append(criteria, map[string]any{tagName: c.Name, tagReadOnly: boolByte(c.ReadOnly), tagRenderType: c.RenderType})
	}
	entries := make([]any, 0, len(b.identities))
	for _, id := range b.sortedIDsLocked() {
		k := b.identities[id]
		e := map[string]any{tagIdentityType: uint8(k.Type), tagScoreboardID: int64(id)}
		switch k.Type {
		case Player:
			e[tagPlayerID] = k.UniqueID
		case Entity:
			e[tagEntityID] = k.UniqueID
		case FakePlayer:
			e[tagFakePlayerName] = k.Name
		}
		entries = append(entries, e)
	}
	return map[string]any{
		tagObjectives: objectives, tagDisplayObjectives: displays, tagEntries: entries, tagLastUniqueID: b.lastID,
		tagCriteriaList: criteria,
	}
}

// sortedIDsLocked are the identity numbers, lowest first.
func (b *Board) sortedIDsLocked() []ID {
	out := make([]ID, 0, len(b.identities))
	for id := range b.identities {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// compounds are the compounds of an NBT list.
func compounds(v any) []map[string]any {
	list, _ := v.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		if c, ok := e.(map[string]any); ok {
			out = append(out, c)
		}
	}
	if typed, ok := v.([]map[string]any); ok {
		out = append(out, typed...)
	}
	return out
}

// num reads an NBT whole number of any width.
func num(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int16:
		return int64(n)
	case int8:
		return int64(n)
	case uint8:
		return int64(n)
	}
	return 0
}

// boolByte is a flag as NBT writes it: 1 for true, 0 for false.
func boolByte(v bool) uint8 {
	if v {
		return 1
	}
	return 0
}
