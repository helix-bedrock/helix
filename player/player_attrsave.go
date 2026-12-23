package player

import (
	"github.com/helix-bedrock/entity/attribute"
	"github.com/helix-bedrock/world/nbtkey"
)

// Saving and loading attribute instances in BDS's "Attributes" format, for mobs and
// players alike (BDS shares the code; helix-memory research note attributes-modifiers).
// Each entry always has Name, Base, DefaultMin, DefaultMax, Min, Max and Current; Modifiers
// only when the attribute has a modifier to save. Loading reads each key only when it is
// there (entity/attribute's Restore).

// Keys of a saved attribute modifier (BDS's "Modifiers" list in an attribute entry). They
// are not in the world library's nbtkey yet.
const (
	// attrKeyModifiers is an attribute entry's modifier list (TAG_List of TAG_Compound).
	attrKeyModifiers = "Modifiers"
	// attrKeyAmount is a modifier's amount (TAG_Float).
	attrKeyAmount = "Amount"
	// attrKeyOperation is a modifier's operation (TAG_Int: 0 add, 1 multiply base,
	// 2 multiply total, 3 cap).
	attrKeyOperation = "Operation"
	// attrKeyOperand is what a modifier changes (TAG_Int: 0 minimum, 1 maximum, 2 value); a
	// save without it means the value.
	attrKeyOperand = "Operand"
	// attrKeyUUIDMost and attrKeyUUIDLeast are a modifier's UUID halves (TAG_Long each).
	attrKeyUUIDMost  = "UUIDMost"
	attrKeyUUIDLeast = "UUIDLeast"
)

// attributeEntry is a as BDS writes it into an "Attributes" list.
func attributeEntry(a *attribute.Instance) map[string]any {
	m := map[string]any{
		nbtkey.Name: a.Name(), nbtkey.Base: a.Base(), nbtkey.DefaultMin: a.DefaultMin(), nbtkey.DefaultMax: a.DefaultMax(),
		nbtkey.Min: a.Min(), nbtkey.Max: a.Max(), nbtkey.Current: a.Value(),
	}
	var mods []any
	for _, mod := range a.Modifiers() {
		if !mod.Saved {
			continue
		}
		most, least := mod.ID.Halves()
		mods = append(mods, map[string]any{
			nbtkey.Name: mod.Name, attrKeyAmount: mod.Amount, attrKeyOperation: int32(mod.Operation), attrKeyOperand: int32(mod.Operand),
			attrKeyUUIDMost: most, attrKeyUUIDLeast: least,
		})
	}
	if len(mods) > 0 {
		m[attrKeyModifiers] = mods
	}
	return m
}

// savedAttribute reads a saved "Attributes" entry for attribute.Instance.Restore: the
// fields it has and its modifiers, each marked saved. Entries of the wrong type are skipped.
func savedAttribute(m map[string]any) attribute.Saved {
	var s attribute.Saved
	read := func(key string, bit uint8, to *float32) {
		if v, ok := m[key].(float32); ok {
			*to = v
			s.Has |= bit
		}
	}
	read(nbtkey.Base, attribute.HasBase, &s.Base)
	read(nbtkey.DefaultMin, attribute.HasDefaultMin, &s.DefaultMin)
	read(nbtkey.DefaultMax, attribute.HasDefaultMax, &s.DefaultMax)
	read(nbtkey.Min, attribute.HasMin, &s.Min)
	read(nbtkey.Max, attribute.HasMax, &s.Max)
	read(nbtkey.Current, attribute.HasCurrent, &s.Current)
	list, _ := m[attrKeyModifiers].([]any)
	for _, e := range list {
		mm, ok := e.(map[string]any)
		if !ok {
			continue
		}
		mod := attribute.Modifier{Operand: attribute.OperandValue, Saved: true}
		mod.Name, _ = mm[nbtkey.Name].(string)
		mod.Amount, _ = mm[attrKeyAmount].(float32)
		if op, ok := mm[attrKeyOperation].(int32); ok && op >= 0 && op <= int32(attribute.OperationCap) {
			mod.Operation = attribute.Operation(op)
		}
		if op, ok := mm[attrKeyOperand].(int32); ok && op >= 0 && op <= int32(attribute.OperandValue) {
			mod.Operand = attribute.Operand(op)
		}
		most, _ := mm[attrKeyUUIDMost].(int64)
		least, _ := mm[attrKeyUUIDLeast].(int64)
		mod.ID = attribute.FromHalves(most, least)
		s.Modifiers = append(s.Modifiers, mod)
	}
	return s
}

// savedEntry is the entry for the attribute name in a saved "Attributes" list; false when
// the list has none.
func savedEntry(list any, name string) (map[string]any, bool) {
	l, _ := list.([]any)
	for _, a := range l {
		if m, ok := a.(map[string]any); ok && m[nbtkey.Name] == name {
			return m, true
		}
	}
	return nil, false
}
