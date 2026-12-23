package vanilla

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/server/ops"
)

// BDS 1.21.3's /op and /deop (OpCommand, DeOpCommand), checked by name in 1.26.60: level
// Admin, one argument "player" naming players. /op makes each target an operator, writes it to
// permissions.json and tells it commands.op.message; a target that is an operator already
// fails. /deop makes each target a member and tells it commands.deop.message. The runner gets
// commands.op.failed and commands.op.success (deop alike) with the names, comma-separated.
//
// Helix differs where its operator list does (package ops): /op writes the target's XUID only
// when Xbox Live vouched for it, and with online mode off makes the target an operator until
// it leaves without writing anything. /deop takes the player's entries out of the list where
// BDS writes "member". Helix's own addition: a name of a player who is not online is accepted,
// /op adding an entry bound to the first Xbox Live account that joins with that name, /deop
// taking that name's entries out.

// opSpec is /op.
var opSpec = command.Spec{
	Name: commandname.Op, Permission: command.Admin,
	Overloads: []command.Runnable{opOverload{}, opNameOverload{}},
}

// deopSpec is /deop.
var deopSpec = command.Spec{
	Name: commandname.Deop, Permission: command.Admin,
	Overloads: []command.Runnable{deopOverload{}, deopNameOverload{}},
}

// permissionSpec is /permission, the console's: reload reads permissions.json again, list prints
// its entries (in Helix's own form, where BDS prints JSON) and set gives players a level.
var permissionSpec = command.Spec{
	Name: commandname.Permission, Permission: command.Owner,
	Overloads: []command.Runnable{permissionFile{}, permissionSet{}},
}

// opOverload is /op <player>, players online.
type opOverload struct {
	Player command.Targets
}

// opNameOverload is /op <player> with the name of a player who is not online.
type opNameOverload struct {
	Player string
}

// deopOverload is /deop <player>, players online.
type deopOverload struct {
	Player command.Targets
}

// deopNameOverload is /deop <player> with the name of a player who is not online.
type deopNameOverload struct {
	Player string
}

// permissionFile is /permission <reload|list>.
type permissionFile struct {
	Action permissionAction
}

// permissionSet is /permission set <player> [permission]: without a level, operator.
type permissionSet struct {
	Action     permissionAction
	Player     command.Targets
	Permission command.Optional[command.PermissionLevel]
}

// permissionAction is what /permission does: set, list or reload.
type permissionAction string

// Type is BDS's name of the list.
func (permissionAction) Type() string { return commandenum.PermissionsAction }

// operators is the runner's server's operator list, failing with BDS's unknown error when there
// is none.
func operators(src command.Source, out *command.Output) (*ops.List, bool) {
	if h, ok := player.SourceHost(src); ok && h.Operators() != nil {
		return h.Operators(), true
	}
	out.Error("This server has no operator list.")
	return nil, false
}

// Run makes each target an operator.
func (c opOverload) Run(src command.Source, out *command.Output) {
	list, ok := operators(src, out)
	if !ok {
		return
	}
	var done, failed []string
	for _, p := range players(c.Player.List) {
		if list.IsOperator(p) {
			failed = append(failed, p.Name())
			continue
		}
		p.Run(makeOperator)
		done = append(done, p.Name())
	}
	report(out, messagekey.CommandsOpSuccess, done, messagekey.CommandsOpFailed, failed)
}

// makeOperator makes a player an operator, in the operator list too, and tells it so, unless a
// PermissionChangeEvent listener refuses it. Runs: the player's region.
func makeOperator(p *player.Player) {
	if p.GivePermission(player.PermissionOperator) {
		p.MessageTranslated(messagekey.CommandsOpMessage)
	}
}

// Run adds an entry for a player who is not online, bound when it joins.
func (c opNameOverload) Run(src command.Source, out *command.Output) {
	name := strings.TrimSpace(c.Player)
	if strings.HasPrefix(name, "@") || name == "" {
		out.Fail(command.KeyNoTarget)
		return
	}
	list, ok := operators(src, out)
	if !ok {
		return
	}
	for _, e := range list.List() {
		if e.Level == ops.Operator && strings.EqualFold(e.Name, name) {
			out.Fail(messagekey.CommandsOpFailed, name)
			return
		}
	}
	if err := list.Add(ops.Entry{Name: name, Level: ops.Operator}); err != nil {
		out.Fail(messagekey.CommandsOpFailed, name)
		out.Errorf("Could not save the operator list: %v", err)
		return
	}
	out.Success(messagekey.CommandsOpSuccess, name)
}

// Run makes each target a member.
func (c deopOverload) Run(src command.Source, out *command.Output) {
	if _, ok := operators(src, out); !ok {
		return
	}
	var done []string
	for _, p := range players(c.Player.List) {
		p.Run(makeMember)
		done = append(done, p.Name())
	}
	report(out, messagekey.CommandsDeopSuccess, done, messagekey.CommandsDeopFailed, nil)
}

// makeMember makes a player a member, taking it out of the operator list, and tells it so,
// unless a PermissionChangeEvent listener refuses it. Runs: the player's region.
func makeMember(p *player.Player) {
	if p.GivePermission(player.PermissionMember) {
		p.MessageTranslated(messagekey.CommandsDeopMessage)
	}
}

// Run takes a name that is not online out of the list.
func (c deopNameOverload) Run(src command.Source, out *command.Output) {
	name := strings.TrimSpace(c.Player)
	if strings.HasPrefix(name, "@") || name == "" {
		out.Fail(command.KeyNoTarget)
		return
	}
	list, ok := operators(src, out)
	if !ok {
		return
	}
	removed, err := list.Remove(name)
	if err != nil {
		out.Errorf("Could not save the operator list: %v", err)
	}
	if !removed {
		out.Fail(messagekey.CommandsDeopFailed, name)
		return
	}
	out.Success(messagekey.CommandsDeopSuccess, name)
}

// report gives the runner BDS's lines: failedKey with the names that failed, then doneKey with
// those done, each only when it has names.
func report(out *command.Output, doneKey string, done []string, failedKey string, failed []string) {
	if len(failed) > 0 {
		out.Fail(failedKey, strings.Join(failed, ", "))
	}
	if len(done) > 0 {
		out.Success(doneKey, strings.Join(done, ", "))
	}
}

// Run reads permissions.json again or prints it. Set needs a player.
func (c permissionFile) Run(src command.Source, out *command.Output) {
	list, ok := operators(src, out)
	switch {
	case !ok:
	case c.Action == commandword.Reload:
		reloadOperators(list, out)
	case c.Action == commandword.List:
		printOperators(list, out)
	default:
		out.Fail(command.KeyNoTarget)
	}
}

// Run gives every player named the level, in the operator list too.
func (c permissionSet) Run(src command.Source, out *command.Output) {
	if c.Action != commandword.Set {
		permissionFile{Action: c.Action}.Run(src, out)
		return
	}
	level := ops.Operator
	if c.Permission.Set {
		level, _ = ops.ParseLevel(string(c.Permission.Value))
	}
	list, ok := onlyPlayers(out, c.Player.List)
	if !ok {
		return
	}
	for _, p := range list {
		p.Run(func(p *player.Player) { p.GivePermission(uint8(level)) })
		out.Succeed()
	}
}

// reloadOperators reads permissions.json again; online players get their new levels.
func reloadOperators(list *ops.List, out *command.Output) {
	err := list.Reload()
	switch {
	case errors.Is(err, fs.ErrNotExist) || list.Path() == "":
		out.Fail(messagekey.CommandPermissionsReloadFailFilenotfound)
	case err != nil:
		out.Errorf("%s does not read, so the last good list stays: %v", list.Path(), err)
	default:
		out.Success(messagekey.CommandsOpsReloaded)
		out.Success(messagekey.CommandsPermissionsReloaded)
	}
}

// printOperators prints every entry of the list: its level, name and XUID.
func printOperators(list *ops.List, out *command.Output) {
	entries := list.List()
	out.Printf("%d entries in %s:", len(entries), list.Path())
	for _, e := range entries {
		name, xuid := e.Name, e.XUID
		if name == "" {
			name = "(no name)"
		}
		if xuid == "" {
			xuid = "(binds on first join)"
		}
		out.Printf("%s %s %s", e.Level, name, xuid)
	}
	if !list.Trusted() {
		out.Error("Online mode is off: the list grants nothing.")
	}
}
