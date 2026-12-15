package player

import (
	"testing"

	"github.com/helix-bedrock/entity/attribute"
)

// A saved modifier goes into BDS's entry with its UUID halves and comes back the same; one
// not marked saved (an effect's) stays out.
func TestAttributeModifiersSaved(t *testing.T) {
	a := attribute.New("minecraft:follow_range", 0, 16, 2048, false)
	bonus := attribute.Modifier{ID: attribute.MustUUID("11112222-3333-4444-5555-666677778888"), Name: "RandomSpawnBonus", Amount: 1.2, Operation: attribute.OperationMultiplyTotal, Operand: attribute.OperandValue, Saved: true}
	a.AddModifier(bonus)
	a.AddModifier(attribute.Modifier{ID: speedModifierID, Amount: 0.5, Operation: attribute.OperationAdd, Operand: attribute.OperandValue})
	entry := attributeEntry(&a)
	if mods, _ := entry[attrKeyModifiers].([]any); len(mods) != 1 {
		t.Fatalf("saved modifiers %v, want the bonus alone", entry[attrKeyModifiers])
	}
	b := attribute.New("minecraft:follow_range", 0, 16, 2048, false)
	b.Restore(savedAttribute(entry))
	got, ok := b.Modifier(bonus.ID)
	if !ok || got != bonus {
		t.Fatalf("loaded %+v, want %+v", got, bonus)
	}
	// As BDS loads it, the saved Current stands until a modifier next changes.
	if want, _ := entry["Current"].(float32); b.Value() != want {
		t.Errorf("follow range %v, want the saved %v", b.Value(), want)
	}
}
