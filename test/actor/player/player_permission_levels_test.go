package player_test

import (
	"path/filepath"
	"testing"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/internal/playertest"
	"github.com/helix-bedrock/helix/server/ops"
	"github.com/helix-bedrock/protocol/packet"
)

// defaultPermissionsID is the unique ID the permission screen names instead of a player's to change the level of new
// players.
const defaultPermissionsID = -1

// permissionGame is a server with an operator (1), a member (2) and a listener that keeps the last
// PermissionChangeEvent and cancels it while refuse is set.
type permissionGame struct {
	*playertest.World
	op, member     *player.Player
	opIn, memberIn *player.Inside
	last           player.PermissionChangeEvent
	refuse         bool
}

// newPermissionGame starts the server.
func newPermissionGame(t *testing.T) *permissionGame {
	t.Helper()
	g := &permissionGame{}
	g.World = playertest.OpenAlone(t, func(s *player.Setup) {
		if err := player.OnPermissionChange(s, func(e *player.PermissionChangeEvent) {
			if g.refuse {
				e.Cancel()
			}
			g.last = player.PermissionChangeEvent{Player: e.Player, By: e.By, Old: e.Old, New: e.New, Abilities: e.Abilities}
		}, player.Normal); err != nil {
			t.Fatal(err)
		}
	})
	*g.HostIn.Commands = command.NewManager(nil)
	g.StartGlobal(t)
	g.op, g.opIn = g.Player, g.In
	g.member, g.memberIn = g.Guest(t)
	*g.opIn.UniqueID, *g.memberIn.UniqueID = 1, 2
	*g.opIn.Name, *g.memberIn.Name = "op", "member"
	g.opIn.Abilities.SetPermission(player.PermissionOperator)
	*g.opIn.Flush, *g.memberIn.Flush = func() {}, func() {}
	g.HostIn.SetOnline(g.op, g.member)
	return g
}

// ask sends the permission screen's request from by and runs what it queued on both players.
func (g *permissionGame) ask(by *player.Inside, target int64, level int32, flags uint16) {
	by.RequestPermissions(&packet.RequestPermissions{EntityUniqueID: target, PermissionLevel: level, RequestedPermissions: flags})
	g.opIn.RunQueued()
	g.memberIn.RunQueued()
}

// Requests that must change nothing: only the sender's own right counts, whatever the packet
// says, and a player or level that does not exist is refused.
func TestPermissionRequestsRefused(t *testing.T) {
	t.Parallel()
	all := uint16(player.NewAbilitySet(player.AbilityBuild, player.AbilityOperatorCommands, player.AbilityTeleport))
	for name, c := range map[string]struct {
		byMember bool
		target   int64
		level    int32
		flags    uint16
	}{
		"a member changes the operator":            {true, 1, player.PermissionVisitor, 0},
		"a member makes itself operator":           {true, 2, player.PermissionOperator, 0},
		"a member gives itself operator commands":  {true, 2, player.PermissionCustom, all},
		"a member makes itself visitor":            {true, 2, player.PermissionVisitor, 0},
		"nobody has the unique ID":                 {false, 99, player.PermissionOperator, 0},
		"the ID of no player":                      {false, -1, player.PermissionOperator, 0},
		"a level above custom":                     {false, 2, 4, 0},
		"a level whose low byte is the operator's": {false, 2, 256 + player.PermissionOperator, 0},
		"a negative level":                         {false, 2, -1, 0},
	} {
		t.Run(name, func(t *testing.T) {
			g := newPermissionGame(t)
			wantOp, wantMember := *g.opIn.Abilities, *g.memberIn.Abilities
			by := g.opIn
			if c.byMember {
				by = g.memberIn
			}
			g.ask(by, c.target, c.level, c.flags)
			if *g.opIn.Abilities != wantOp || *g.memberIn.Abilities != wantMember {
				t.Errorf("changed: operator %+v, member %+v", *g.opIn.Abilities, *g.memberIn.Abilities)
			}
			if g.last.Player != nil {
				t.Errorf("event fired: %+v", g.last)
			}
		})
	}
}

// Flags of abilities no permission level decides give nothing; the others still count.
func TestPermissionRequestUnknownFlags(t *testing.T) {
	g := newPermissionGame(t)
	other := newPermissionGame(t)
	other.member.SetCustomAbilities(player.NewAbilitySet(player.AbilityBuild))
	want := *other.memberIn.Abilities
	g.ask(g.opIn, 2, player.PermissionCustom, 0xff00|1<<player.AbilityBuild)
	if *g.memberIn.Abilities != want {
		t.Errorf("abilities %+v, want %+v", *g.memberIn.Abilities, want)
	}
}

// An operator's request does what it asks, and the event says who asked and can refuse it.
func TestPermissionRequests(t *testing.T) {
	g := newPermissionGame(t)
	set := player.NewAbilitySet(player.AbilityBuild, player.AbilityTeleport)

	g.refuse = true
	g.ask(g.opIn, 2, player.PermissionCustom, uint16(set))
	if g.last.Player != g.member || g.last.By != g.op || g.last.Old != player.PermissionMember || g.last.New != player.PermissionCustom || g.last.Abilities != set {
		t.Errorf("event %+v", g.last)
	}
	if g.member.Permission() != player.PermissionMember || g.member.SetPermission(player.PermissionOperator) || g.member.CommandPermission() != 0 {
		t.Error("a cancelled change went through")
	}
	g.refuse = false

	g.ask(g.opIn, 2, player.PermissionCustom, uint16(set))
	if g.member.Permission() != player.PermissionCustom || g.member.PermissionAbilities() != set || g.memberIn.Abilities.Flag(player.AbilityOperatorCommands) {
		t.Errorf("custom: level %d, abilities %08b", g.member.Permission(), g.member.PermissionAbilities())
	}
	// The right is an ability: a custom player who gets it may change others too.
	g.ask(g.opIn, 2, player.PermissionCustom, uint16(set.With(player.AbilityOperatorCommands, true)))
	if uint8(g.member.CommandPermission()) != player.CommandPermissionGameDirectors {
		t.Error("operator commands without the command level")
	}
	g.ask(g.memberIn, 1, player.PermissionMember, 0)
	if g.op.Permission() != player.PermissionMember || g.op.CommandPermission() != 0 || g.opIn.Abilities.Flag(player.AbilityOperatorCommands) {
		t.Error("a custom player with operator commands could not change another")
	}
	// Anybody with the right may give up its own.
	g.ask(g.memberIn, 2, player.PermissionVisitor, 0)
	if g.member.Permission() != player.PermissionVisitor || g.member.PermissionAbilities() != 0 {
		t.Error("a player could not lower itself")
	}
}

// A custom set comes back when the level is custom again, and setting one through the API
// fires the event once.
func TestCustomAbilitiesComeBack(t *testing.T) {
	g := newPermissionGame(t)
	set := player.NewAbilitySet(player.AbilityMine, player.AbilityAttackMobs, player.AbilityFlying)
	if set.Has(player.AbilityFlying) {
		t.Error("a set holds an ability no level decides")
	}
	if !g.member.SetCustomAbilities(set) || g.member.PermissionAbilities() != set || g.last.By != nil || g.last.New != player.PermissionCustom {
		t.Fatalf("custom set: %08b, event %+v", g.member.PermissionAbilities(), g.last)
	}
	for _, level := range []uint8{player.PermissionMember, player.PermissionOperator, player.PermissionVisitor} {
		if !g.member.SetPermission(level) || g.member.PermissionAbilities() == set {
			t.Fatalf("level %d kept the custom set", level)
		}
	}
	if !g.member.SetPermission(player.PermissionCustom) || g.member.PermissionAbilities() != set || g.member.CommandPermission() != 0 {
		t.Errorf("custom again: %08b", g.member.PermissionAbilities())
	}
	if g.member.SetPermission(player.PermissionCustom + 1) {
		t.Error("a level that does not exist was set")
	}
}

// The level of new players changes only on the word of somebody who may change permissions,
// and only to a level a new player can have.
func TestDefaultPermissionRequest(t *testing.T) {
	g := newPermissionGame(t)
	g.Host.SetDefaultPermission(player.PermissionMember)
	g.ask(g.memberIn, defaultPermissionsID, player.PermissionOperator, 0)
	g.ask(g.opIn, defaultPermissionsID, player.PermissionCustom, 0xff)
	if lv := g.Host.DefaultPermission(); lv != player.PermissionMember {
		t.Fatalf("a refused request set level %d", lv)
	}
	g.ask(g.opIn, defaultPermissionsID, player.PermissionVisitor, 0)
	if lv := g.Host.DefaultPermission(); lv != player.PermissionVisitor || g.member.Permission() != player.PermissionMember {
		t.Errorf("new players get %d, the member online is %d", lv, g.member.Permission())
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
		"new visitor":               {player.PermissionVisitor, 0, true, player.PermissionVisitor},
		"new operator":              {player.PermissionOperator, 0, true, player.PermissionOperator},
		"member from before":        {player.PermissionOperator, player.PermissionMember, false, player.PermissionMember},
		"operator without entry":    {player.PermissionVisitor, player.PermissionOperator, false, player.PermissionVisitor},
		"custom without entry":      {player.PermissionMember, player.PermissionCustom, false, player.PermissionMember},
		"operator where all are so": {player.PermissionOperator, player.PermissionOperator, false, player.PermissionOperator},
	} {
		g := newPermissionGame(t)
		*g.HostIn.Operators = ops.New(ops.Config{Path: filepath.Join(t.TempDir(), ops.FileName)})
		g.Host.SetDefaultPermission(c.def)
		var saved map[string]any
		if !c.isNew {
			saved = map[string]any{}
			g.memberIn.Abilities.SetPermission(c.saved)
		}
		if g.memberIn.JoinPermission(saved); g.member.Permission() != c.want {
			t.Errorf("%s: level %d, want %d", name, g.member.Permission(), c.want)
		}
	}
}

// Making somebody operator in the permission screen takes the world's achievements; nothing else
// about operators does, and nothing is taken from a world that has none.
func TestScreenOperatorTakesAchievements(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		off  bool
		do   func(g *permissionGame)
		lost bool
	}{
		"operator":         {false, func(g *permissionGame) { g.ask(g.opIn, 2, player.PermissionOperator, 0) }, true},
		"everyone new":     {false, func(g *permissionGame) { g.ask(g.opIn, defaultPermissionsID, player.PermissionOperator, 0) }, true},
		"setting off":      {true, func(g *permissionGame) { g.ask(g.opIn, 2, player.PermissionOperator, 0) }, false},
		"already operator": {false, func(g *permissionGame) { g.ask(g.opIn, 1, player.PermissionOperator, 0) }, false},
		"visitor":          {false, func(g *permissionGame) { g.ask(g.opIn, 2, player.PermissionVisitor, 0) }, false},
		"refused":          {false, func(g *permissionGame) { g.ask(g.memberIn, 2, player.PermissionOperator, 0) }, false},
		"by /op":           {false, func(g *permissionGame) { g.member.GivePermission(player.PermissionOperator) }, false},
	} {
		g := newPermissionGame(t)
		g.HostIn.Level.Achievements = !c.off
		g.Host.SetDefaultPermission(player.PermissionMember)
		if c.do(g); g.Host.AchievementsLost() != c.lost {
			t.Errorf("%s: lost %v", name, !c.lost)
		}
	}
}
