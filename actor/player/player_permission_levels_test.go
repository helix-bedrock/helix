package player

import (
	"testing"
)

// After a rejoin a custom set is there only while the operator list says custom, and saved
// abilities never outrank the level.
func TestPermissionAfterRejoin(t *testing.T) {
	set := NewAbilitySet(AbilityBuild, AbilityOperatorCommands)
	saved := map[string]any{}
	a := DefaultAbilities()
	a.setCustom(set)
	a.save(saved)
	for name, c := range map[string]struct {
		level  uint8
		listed bool
		want   uint8
		set    AbilitySet
	}{
		"custom in the list": {PermissionCustom, true, PermissionCustom, set},
		"not in the list":    {0, false, PermissionMember, NewAbilitySet(AbilityBuild, AbilityMine, AbilityDoorsAndSwitches, AbilityOpenContainers, AbilityAttackPlayers, AbilityAttackMobs)},
		"visitor there":      {PermissionVisitor, true, PermissionVisitor, 0},
	} {
		b := DefaultAbilities()
		b.load(saved)
		if b.settle(b.listedLevel(c.level, c.listed, true, true, PermissionMember)); b.Permission != c.want || b.permissionSet() != c.set {
			t.Errorf("%s: level %d, abilities %08b", name, b.Permission, b.permissionSet())
		}
	}
	b := DefaultAbilities()
	b.load(saved)
	b.Permission, b.CommandPermission = PermissionMember, CommandPermissionOwner
	if b.settle(PermissionMember); b.Flag(AbilityOperatorCommands) || b.CommandPermission != 0 {
		t.Error("a member kept saved operator commands")
	}
}
