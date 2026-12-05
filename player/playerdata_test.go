package player

import "testing"

// Any total experience comes back as it was set, through the level and progress it makes.
func TestTotalExperience(t *testing.T) {
	p, _ := apiWorld(t, func(*Setup) {})
	p.attributes = DefaultAttributes()
	for total := int32(0); total <= 5000; total += 7 {
		p.SetTotalExperience(total)
		if got := p.TotalExperience(); got != total {
			t.Fatalf("SetTotalExperience(%d): level %d progress %v reads back %d", total, p.Level(), p.ExperienceProgress(), got)
		}
	}
	p.SetTotalExperience(-5)
	if p.Level() != 0 || p.TotalExperience() != 0 {
		t.Errorf("negative experience: level %d total %d", p.Level(), p.TotalExperience())
	}
}

// A base set on an attribute (SetMovementSpeed) is saved and loaded, also into a list the
// player was loaded with.
func TestAttributeBaseSaved(t *testing.T) {
	a := DefaultAttributes()
	data := map[string]any{}
	a.save(data) // a fresh list
	a[attrMovement].base, a[attrMovement].current = 0.25, 0.25
	a.save(data) // the list now exists: updated in place
	var b Attributes
	b.load(data)
	if b[attrMovement].base != 0.25 || b.get(attrMovement) != 0.25 {
		t.Fatalf("movement after saving: base %v current %v, want 0.25", b[attrMovement].base, b.get(attrMovement))
	}
}

// A speed ability reads from the highest layer that sets it; flags are not speeds.
func TestAbilitySpeed(t *testing.T) {
	a := DefaultAbilities()
	if a.Speed(AbilityFlySpeed) != 0.05 || a.Speed(AbilityWalkSpeed) != 0.1 {
		t.Fatalf("defaults: fly %v walk %v", a.Speed(AbilityFlySpeed), a.Speed(AbilityWalkSpeed))
	}
	a.SetSpeed(AbilityLayerSpectator, AbilityFlySpeed, 0.3)
	if a.Speed(AbilityFlySpeed) != 0.3 {
		t.Errorf("spectator layer fly speed %v, want 0.3", a.Speed(AbilityFlySpeed))
	}
	a.Unset(AbilityLayerSpectator)
	if a.Speed(AbilityFlySpeed) != 0.05 || a.Speed(AbilityMayFly) != 0 {
		t.Errorf("after unset: fly %v, flag as speed %v", a.Speed(AbilityFlySpeed), a.Speed(AbilityMayFly))
	}
}
