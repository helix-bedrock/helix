package commands

import (
	"errors"
	"io/fs"
	"strings"

	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/helix/player"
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
	Name: "op", Description: "commands.op.description", Permission: command.Admin,
	Overloads: []command.Runnable{opOverload{}, opNameOverload{}},
}

// deopSpec is /deop.
var deopSpec = command.Spec{
	Name: "deop", Description: "commands.deop.description", Permission: command.Admin,
	Overloads: []command.Runnable{deopOverload{}, deopNameOverload{}},
}

// permissionSpec is /permission, the console's: reload reads permissions.json again, as BDS's
// /permission reload; list is Helix's own and prints the entries.
var permissionSpec = command.Spec{
	Name: "permission", Description: "Reloads the operator list (permissions.json), or lists it.", Permission: command.Owner,
	Overloads: []command.Runnable{permissionReload{}, permissionList{}},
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

// permissionReload is /permission reload.
type permissionReload struct {
	Reload command.Literal `cmd:"reload"`
}

// permissionList is /permission list.
type permissionList struct {
	List command.Literal `cmd:"list"`
}

// operators is the runner's server's operator list, failing with BDS's unknown error when there
// is none.
func operators(src command.Source, out *command.Output) (*ops.List, bool) {
	if h, ok := player.SourceHost(src); ok && h.Operators() != nil {
		return h.Operators(), true
	}
	out.Error("This server has no operator list.")
	return nil, false
}

// trusted says the list may write p's XUID: online mode, and Xbox Live vouched for p.
func trusted(list *ops.List, p *player.Player) bool {
	return list.Trusted() && p.Authenticated() && p.XUID() != ""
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
		if trusted(list, p) {
			if err := list.Add(ops.Entry{Name: p.Name(), XUID: p.XUID(), Level: ops.Operator}); err != nil {
				out.Errorf("Could not save the operator list: %v", err)
			}
		}
		p.Run(makeOperator)
		done = append(done, p.Name())
	}
	report(out, "commands.op", done, failed)
}

// makeOperator makes a player an operator and tells it so. Runs: the player's region.
func makeOperator(p *player.Player) {
	if p.CommandPermission() < command.GameDirectors {
		p.SetPermission(player.PermissionOperator)
	}
	p.MessageTranslated("commands.op.message")
}

// Run adds an entry for a player who is not online, bound when it joins.
func (c opNameOverload) Run(src command.Source, out *command.Output) {
	name := strings.TrimSpace(c.Player)
	if strings.HasPrefix(name, "@") || name == "" {
		out.Fail("commands.generic.noTargetMatch")
		return
	}
	list, ok := operators(src, out)
	if !ok {
		return
	}
	for _, e := range list.List() {
		if e.Level == ops.Operator && strings.EqualFold(e.Name, name) {
			out.Fail("commands.op.failed", name)
			return
		}
	}
	if err := list.Add(ops.Entry{Name: name, Level: ops.Operator}); err != nil {
		out.Fail("commands.op.failed", name)
		out.Errorf("Could not save the operator list: %v", err)
		return
	}
	out.Success("commands.op.success", name)
}

// Run makes each target a member.
func (c deopOverload) Run(src command.Source, out *command.Output) {
	list, ok := operators(src, out)
	if !ok {
		return
	}
	var done []string
	for _, p := range players(c.Player.List) {
		if trusted(list, p) {
			if _, err := list.Remove(p.XUID()); err != nil {
				out.Errorf("Could not save the operator list: %v", err)
			}
		}
		if _, err := list.Remove(p.Name()); err != nil {
			out.Errorf("Could not save the operator list: %v", err)
		}
		p.Run(makeMember)
		done = append(done, p.Name())
	}
	report(out, "commands.deop", done, nil)
}

// makeMember makes a player a member and tells it so. Runs: the player's region.
func makeMember(p *player.Player) {
	p.SetPermission(player.PermissionMember)
	p.MessageTranslated("commands.deop.message")
}

// Run takes a name that is not online out of the list.
func (c deopNameOverload) Run(src command.Source, out *command.Output) {
	name := strings.TrimSpace(c.Player)
	if strings.HasPrefix(name, "@") || name == "" {
		out.Fail("commands.generic.noTargetMatch")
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
		out.Fail("commands.deop.failed", name)
		return
	}
	out.Success("commands.deop.success", name)
}

// report gives the runner BDS's lines: key.failed with the names that failed, then key.success
// with those done, each only when it has names.
func report(out *command.Output, key string, done, failed []string) {
	if len(failed) > 0 {
		out.Fail(key+".failed", strings.Join(failed, ", "))
	}
	if len(done) > 0 {
		out.Success(key+".success", strings.Join(done, ", "))
	}
}

// Run reads permissions.json again; online players get their new levels.
func (permissionReload) Run(src command.Source, out *command.Output) {
	list, ok := operators(src, out)
	if !ok {
		return
	}
	err := list.Reload()
	switch {
	case errors.Is(err, fs.ErrNotExist) || list.Path() == "":
		out.Fail("command.permissions.reload.fail.filenotfound")
	case err != nil:
		out.Errorf("%s does not read, so the last good list stays: %v", list.Path(), err)
	default:
		out.Success("commands.ops.reloaded")
		out.Success("commands.permissions.reloaded")
	}
}

// Run prints every entry of the list: its level, name and XUID.
func (permissionList) Run(src command.Source, out *command.Output) {
	list, ok := operators(src, out)
	if !ok {
		return
	}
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
