package player

import (
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/protocol/packet"

	"github.com/helix-bedrock/helix/server/ops"
)

// permissionGame is a server with an operator (1), a member (2) and a listener that keeps the
// last PermissionChangeEvent and cancels it while refuse is set.
func permissionGame(t *testing.T) (op, member *Player, last *PermissionChangeEvent, refuse *bool) {
	t.Helper()
	op, last, refuse = testPlayer(t), &PermissionChangeEvent{}, new(bool)
	craftGame(t, op, func(s *Setup) {
		op.s.commands = s.h.commands
		if err := OnPermissionChange(s, func(e *PermissionChangeEvent) {
			if *refuse {
				e.Cancel()
			}
			*last = PermissionChangeEvent{Player: e.Player, By: e.By, Old: e.Old, New: e.New, Abilities: e.Abilities}
		}, Normal); err != nil {
			t.Fatal(err)
		}
	})
	op.s.global = newGlobal(nil)
	member = &Player{s: op.s, abilities: DefaultAbilities(), attributes: DefaultAttributes()}
	op.uniqueID, member.uniqueID = 1, 2
	op.name, member.name = "op", "member"
	op.abilities.SetPermission(PermissionOperator)
	for _, p := range []*Player{op, member} {
		p.flush = func() {}
	}
	op.s.global.list.Store(&[]*Player{op, member})
	return op, member, last, refuse
}

// ask sends the permission screen's request from by and runs what it queued on the players.
func ask(by *Player, target int64, level int32, flags uint16, players ...*Player) {
	handleRequestPermissions(by, &packet.RequestPermissions{EntityUniqueID: target, PermissionLevel: level, RequestedPermissions: flags})
	for _, p := range players {
		p.runQueued()
	}
}

// Requests that must change nothing: only the sender's own right counts, whatever the packet
// says, and a player or level that does not exist is refused.
func TestPermissionRequestsRefused(t *testing.T) {
	t.Parallel()
	all := uint16(NewAbilitySet(AbilityBuild, AbilityOperatorCommands, AbilityTeleport))
	for name, c := range map[string]struct {
		byMember bool
		target   int64
		level    int32
		flags    uint16
	}{
		"a member changes the operator":            {true, 1, PermissionVisitor, 0},
		"a member makes itself operator":           {true, 2, PermissionOperator, 0},
		"a member gives itself operator commands":  {true, 2, PermissionCustom, all},
		"a member makes itself visitor":            {true, 2, PermissionVisitor, 0},
		"nobody has the unique ID":                 {false, 99, PermissionOperator, 0},
		"the ID of no player":                      {false, -1, PermissionOperator, 0},
		"a level above custom":                     {false, 2, 4, 0},
		"a level whose low byte is the operator's": {false, 2, 256 + PermissionOperator, 0},
		"a negative level":                         {false, 2, -1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			op, member, last, _ := permissionGame(t)
			wantOp, wantMember := op.abilities, member.abilities
			by := op
			if c.byMember {
				by = member
			}
			ask(by, c.target, c.level, c.flags, op, member)
			if op.abilities != wantOp || member.abilities != wantMember {
				t.Errorf("changed: operator %+v, member %+v", op.abilities, member.abilities)
			}
			if last.Player != nil {
				t.Errorf("event fired: %+v", last)
			}
		})
	}
}

// Flags of abilities no permission level decides give nothing; the others still count.
func TestPermissionRequestUnknownFlags(t *testing.T) {
	op, member, _, _ := permissionGame(t)
	want := member.abilities
	want.setCustom(NewAbilitySet(AbilityBuild))
	ask(op, 2, PermissionCustom, 0xff00|1<<AbilityBuild, op, member)
	if member.abilities != want {
		t.Errorf("abilities %+v, want %+v", member.abilities, want)
	}
}

// An operator's request does what it asks, and the event says who asked and can refuse it.
func TestPermissionRequests(t *testing.T) {
	op, member, last, refuse := permissionGame(t)
	set := NewAbilitySet(AbilityBuild, AbilityTeleport)

	*refuse = true
	ask(op, 2, PermissionCustom, uint16(set), op, member)
	if last.Player != member || last.By != op || last.Old != PermissionMember || last.New != PermissionCustom || last.Abilities != set {
		t.Errorf("event %+v", last)
	}
	if member.Permission() != PermissionMember || member.SetPermission(PermissionOperator) || member.CommandPermission() != 0 {
		t.Error("a cancelled change went through")
	}
	*refuse = false

	ask(op, 2, PermissionCustom, uint16(set), op, member)
	if member.Permission() != PermissionCustom || member.PermissionAbilities() != set || member.mayChangePermissions() {
		t.Errorf("custom: level %d, abilities %08b", member.Permission(), member.PermissionAbilities())
	}
	// The right is an ability: a custom player who gets it may change others too.
	ask(op, 2, PermissionCustom, uint16(set.With(AbilityOperatorCommands, true)), op, member)
	if uint8(member.CommandPermission()) != CommandPermissionGameDirectors {
		t.Error("operator commands without the command level")
	}
	ask(member, 1, PermissionMember, 0, op, member)
	if op.Permission() != PermissionMember || op.CommandPermission() != 0 || op.mayChangePermissions() {
		t.Error("a custom player with operator commands could not change another")
	}
	// Anybody with the right may give up its own.
	ask(member, 2, PermissionVisitor, 0, op, member)
	if member.Permission() != PermissionVisitor || member.PermissionAbilities() != 0 {
		t.Error("a player could not lower itself")
	}
}

// A custom set comes back when the level is custom again, and setting one through the API
// fires the event once.
func TestCustomAbilitiesComeBack(t *testing.T) {
	_, p, last, _ := permissionGame(t)
	set := NewAbilitySet(AbilityMine, AbilityAttackMobs, AbilityFlying)
	if set.Has(AbilityFlying) {
		t.Error("a set holds an ability no level decides")
	}
	if !p.SetCustomAbilities(set) || p.PermissionAbilities() != set || last.By != nil || last.New != PermissionCustom {
		t.Fatalf("custom set: %08b, event %+v", p.PermissionAbilities(), last)
	}
	for _, level := range []uint8{PermissionMember, PermissionOperator, PermissionVisitor} {
		if !p.SetPermission(level) || p.PermissionAbilities() == set {
			t.Fatalf("level %d kept the custom set", level)
		}
	}
	if !p.SetPermission(PermissionCustom) || p.PermissionAbilities() != set || p.CommandPermission() != 0 {
		t.Errorf("custom again: %08b", p.PermissionAbilities())
	}
	if p.SetPermission(PermissionCustom + 1) {
		t.Error("a level that does not exist was set")
	}
}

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

// The level of new players changes only on the word of somebody who may change permissions,
// and only to a level a new player can have.
func TestDefaultPermissionRequest(t *testing.T) {
	op, member, _, _ := permissionGame(t)
	op.s.SetDefaultPermission(PermissionMember)
	ask(member, defaultPermissionsID, PermissionOperator, 0)
	ask(op, defaultPermissionsID, PermissionCustom, 0xff)
	if lv := op.s.DefaultPermission(); lv != PermissionMember {
		t.Fatalf("a refused request set level %d", lv)
	}
	ask(op, defaultPermissionsID, PermissionVisitor, 0)
	if lv := op.s.DefaultPermission(); lv != PermissionVisitor || member.Permission() != PermissionMember {
		t.Errorf("new players get %d, the member online is %d", lv, member.Permission())
	}
}

// A new player starts at the server's level for new players, one who was here before keeps its
// own, and an operator or custom player who is not in the list falls back to it.
func TestDefaultPermissionOnJoin(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		def, saved uint8
		isNew      bool
		want       uint8
	}{
		"new visitor":               {PermissionVisitor, 0, true, PermissionVisitor},
		"new operator":              {PermissionOperator, 0, true, PermissionOperator},
		"member from before":        {PermissionOperator, PermissionMember, false, PermissionMember},
		"operator without entry":    {PermissionVisitor, PermissionOperator, false, PermissionVisitor},
		"custom without entry":      {PermissionMember, PermissionCustom, false, PermissionMember},
		"operator where all are so": {PermissionOperator, PermissionOperator, false, PermissionOperator},
	} {
		op, p, _, _ := permissionGame(t)
		op.s.operators = ops.New(ops.Config{Path: filepath.Join(t.TempDir(), ops.FileName), Log: op.s.log})
		op.s.SetDefaultPermission(c.def)
		if !c.isNew {
			p.saved = map[string]any{}
			p.abilities.SetPermission(c.saved)
		}
		if p.joinPermission(); p.Permission() != c.want {
			t.Errorf("%s: level %d, want %d", name, p.Permission(), c.want)
		}
	}
}

// Making somebody operator in the permission screen takes the world's achievements; nothing else
// about operators does, and nothing is taken from a world that has none.
func TestScreenOperatorTakesAchievements(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		off  bool
		do   func(op, member *Player)
		lost bool
	}{
		"operator":         {false, func(op, m *Player) { ask(op, 2, PermissionOperator, 0, op, m) }, true},
		"everyone new":     {false, func(op, m *Player) { ask(op, defaultPermissionsID, PermissionOperator, 0) }, true},
		"setting off":      {true, func(op, m *Player) { ask(op, 2, PermissionOperator, 0, op, m) }, false},
		"already operator": {false, func(op, m *Player) { ask(op, 1, PermissionOperator, 0, op, m) }, false},
		"visitor":          {false, func(op, m *Player) { ask(op, 2, PermissionVisitor, 0, op, m) }, false},
		"refused":          {false, func(op, m *Player) { ask(m, 2, PermissionOperator, 0, op, m) }, false},
		"by /op":           {false, func(op, m *Player) { m.GivePermission(PermissionOperator) }, false},
	} {
		op, member, _, _ := permissionGame(t)
		op.s.level.Achievements = !c.off
		op.s.SetDefaultPermission(PermissionMember)
		if c.do(op, member); op.s.AchievementsLost() != c.lost {
			t.Errorf("%s: lost %v", name, !c.lost)
		}
	}
}
