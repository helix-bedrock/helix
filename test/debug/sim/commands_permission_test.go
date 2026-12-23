package sim_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/debug/sim"
	"github.com/helix-bedrock/protocol/packet"
)

// permissionWorld is a server in a folder of its own that a test stops and starts again.
type permissionWorld struct {
	*sim.World
	conf sim.Config
	lat  sim.Latencies
}

// start starts the server on its folder.
func (w *permissionWorld) start(ctx context.Context, t *testing.T) {
	t.Helper()
	s, err := sim.Start(ctx, w.conf, 0)
	if err != nil {
		t.Fatal(err)
	}
	w.World = s
}

// stop stops the server, which saves it.
func (w *permissionWorld) stop(t *testing.T) {
	t.Helper()
	if err := w.Close(); err != nil {
		t.Error(err)
	}
}

// join lets a player in, as who again was when it is set, and waits until it is online.
func (w *permissionWorld) join(ctx context.Context, t *testing.T, name string, again *sim.Bot) *sim.Bot {
	t.Helper()
	record := []uint32{packet.IDUpdateAbilities, packet.IDCommandOutput}
	var b *sim.Bot
	var err error
	if again == nil {
		b, err = sim.NewBot(ctx, w.Memory, name, 1, &w.lat, record...)
	} else {
		b, err = sim.JoinAs(ctx, w.Memory, again.Identity, again.SelfSigned, 1, &w.lat, record...)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	eventually(t, name+" online", func() bool { _, ok := w.Host.FindName(name); return ok })
	return b
}

// level is the permission level and abilities the bot's player has on the server.
func (w *permissionWorld) level(ctx context.Context, t *testing.T, b *sim.Bot) (level uint8, set player.AbilitySet) {
	t.Helper()
	onPlayer(ctx, t, w.World, b, func(p *player.Player) { level, set = p.Permission(), p.PermissionAbilities() })
	return level, set
}

// told is the level the bot was last told it has.
func told(b *sim.Bot) (level, commands byte) {
	list := b.Received(packet.IDUpdateAbilities)
	for _, pk := range slices.Backward(list) {
		if a, ok := pk.(*packet.UpdateAbilities); ok && a.AbilityData.EntityUniqueID == b.UniqueID {
			return a.AbilityData.PlayerPermissions, a.AbilityData.CommandPermissions
		}
	}
	return player.PermissionCustom, 0
}

// TestPermissionCommand gives a player each level from the console: its abilities change and it is
// told at once. A player may not run it, an operator neither. A level that needs no word of the operator
// list outlives a restart; with online mode off an operator is a member again.
func TestPermissionCommand(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	w := &permissionWorld{conf: sim.Config{Dir: t.TempDir()}}
	w.start(ctx, t)
	alpha := w.join(ctx, t, "alpha", nil)

	visitor, member := player.NewAbilitySet(), player.NewAbilitySet(player.AbilityBuild, player.AbilityMine,
		player.AbilityDoorsAndSwitches, player.AbilityOpenContainers, player.AbilityAttackPlayers, player.AbilityAttackMobs)
	operator := member.With(player.AbilityOperatorCommands, true).With(player.AbilityTeleport, true)
	check := func(what string, wantLevel uint8, want player.AbilitySet) {
		t.Helper()
		if level, set := w.level(ctx, t, alpha); level != wantLevel || set != want {
			t.Errorf("%s: level %d with abilities %08b, want %d with %08b", what, level, set, wantLevel, want)
		}
	}
	for _, c := range []struct {
		line     string
		level    uint8
		set      player.AbilitySet
		commands byte
	}{
		{"permission set alpha visitor", player.PermissionVisitor, visitor, player.CommandPermissionAny},
		{"permission set alpha member", player.PermissionMember, member, player.CommandPermissionAny},
		{"permission set @a operator", player.PermissionOperator, operator, player.CommandPermissionGameDirectors},
		{"permission set alpha visitor", player.PermissionVisitor, visitor, player.CommandPermissionAny},
		{"permission set alpha", player.PermissionOperator, operator, player.CommandPermissionGameDirectors},
	} {
		if out := w.Host.RunConsole(c.line); len(out.Messages()) != 0 || out.Successes() != 1 {
			t.Errorf("%s: %d done, answered %s", c.line, out.Successes(), answerText(out.Messages()))
		}
		check(c.line, c.level, c.set)
		eventually(t, "the abilities of "+c.line, func() bool {
			level, commands := told(alpha)
			return level == c.level && commands == c.commands
		})
	}
	if out := w.Host.RunConsole("permission set nobody member"); len(out.Messages()) != 1 || out.Messages()[0].Success {
		t.Errorf("a player who is not online: %s", answerText(out.Messages()))
	}

	// The operator it is now may not run it, nor may a member.
	bravo := w.join(ctx, t, "bravo", nil)
	for _, b := range []*sim.Bot{alpha, bravo} {
		if err := b.Send(&packet.CommandRequest{CommandLine: "permission set alpha visitor"}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the answer to "+b.Name, func() bool { return len(b.Received(packet.IDCommandOutput)) == 1 })
		if o, ok := b.Received(packet.IDCommandOutput)[0].(*packet.CommandOutput); !ok || o.OutputMessages[0].Success {
			t.Errorf("%s ran it: %+v", b.Name, o)
		}
		check("asked by "+b.Name, player.PermissionOperator, operator)
	}

	w.stop(t)
	w.start(ctx, t)
	alpha = w.join(ctx, t, "alpha", alpha)
	check("operator after a restart", player.PermissionMember, member)
	w.Host.RunConsole("permission set alpha visitor")
	check("visitor before a restart", player.PermissionVisitor, visitor)
	w.stop(t)
	w.start(ctx, t)
	defer w.stop(t)
	alpha = w.join(ctx, t, "alpha", alpha)
	check("visitor after a restart", player.PermissionVisitor, visitor)
}

// TestTellFromConsole whispers from the console and from a player: only who is named hears it,
// selectors in the message read as names, and the console is told who it went to.
func TestTellFromConsole(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	w := &permissionWorld{}
	w.start(ctx, t)
	defer w.stop(t)
	alpha, bravo := w.join(ctx, t, "alpha", nil), w.join(ctx, t, "bravo", nil)
	whispers := func(b *sim.Bot) (list []string) {
		for _, text := range b.Texts() {
			if text.TextType == packet.TextTypeWhisper {
				list = append(list, text.SourceName+": "+text.Message)
			}
		}
		return list
	}
	for _, c := range []struct{ line, want string }{
		{"tell alpha hello", `+message.display.outgoing ["alpha" "hello"]`},
		{"msg alpha it is @a[name=bravo]!", `+message.display.outgoing ["alpha" "it is bravo!"]`},
		{"w nobody hello", "-generic.noTargetMatch"},
	} {
		if got := answerText(w.Host.RunConsole(c.line).Messages()); got != c.want {
			t.Errorf("%s: answered %s, want %s", c.line, got, c.want)
		}
	}
	// Bravo's own comes last, so what the console sent alpha is there when it is.
	if err := bravo.Send(&packet.CommandRequest{CommandLine: "tell alpha last"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"Server: hello", "Server: it is bravo!", "bravo: last"}
	eventually(t, "the last whisper", func() bool { return slices.Contains(whispers(alpha), want[2]) })
	if got := whispers(alpha); !slices.Equal(got, want) {
		t.Errorf("alpha heard %q, want %q", got, want)
	}
	eventually(t, "bravo's own line", func() bool { return len(whispers(bravo)) > 0 })
	if got := whispers(bravo); !slices.Equal(got, []string{"alpha: last"}) {
		t.Errorf("bravo heard %q, want its own line only", got)
	}
}
