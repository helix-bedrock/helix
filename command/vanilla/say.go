package vanilla

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol/packet"
)

// /say, /me, /list and /kick as BDS 1.26.70 has them.

var saySpec = command.Spec{
	Name: commandname.Say, Permission: command.GameDirectors,
	Overloads: []command.Runnable{say{}},
}

var meSpec = command.Spec{
	Name: commandname.Me, Permission: command.Any,
	Overloads: []command.Runnable{me{}},
}

var listSpec = command.Spec{
	Name: commandname.List, Permission: command.Any,
	Overloads: []command.Runnable{list{}},
}

var kickSpec = command.Spec{
	Name: commandname.Kick, Permission: command.GameDirectors,
	Overloads: []command.Runnable{kick{}},
}

// messageText is a message argument as everyone reads it: each selector in it becomes the
// names it finds, ", " between them, or nothing when it finds nobody.
func messageText(src command.Source, text string) string {
	var b strings.Builder
	for {
		at := strings.IndexByte(text, '@')
		if at < 0 {
			break
		}
		b.WriteString(text[:at])
		text = text[at:]
		end := SelectorEnd(text)
		sel, ok := command.ParseSelector(text[:end])
		if !ok || sel.Kind == "" {
			b.WriteByte('@')
			text = text[1:]
			continue
		}
		b.WriteString(targetNames(src.Targets(sel)))
		text = text[end:]
	}
	b.WriteString(text)
	return b.String()
}

// SelectorEnd is where the selector text starts with ends: after its letters and, if it has
// them, its arguments' brackets, which may stand apart.
func SelectorEnd(text string) int {
	end := 1
	for end < len(text) && (text[end] >= 'a' && text[end] <= 'z' || text[end] >= 'A' && text[end] <= 'Z') {
		end++
	}
	args := end
	for args < len(text) && text[args] == ' ' {
		args++
	}
	if args == len(text) || text[args] != '[' {
		return end
	}
	depth, quote := 0, false
	for i := args; i < len(text); i++ {
		switch c := text[i]; {
		case c == '"':
			quote = !quote
		case quote:
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			if depth--; depth == 0 {
				return i + 1
			}
		}
	}
	return end
}

// say is /say <message>.
type say struct {
	Message command.Text
}

// Run tells everyone the message with the source's name before it.
func (c say) Run(src command.Source, out *command.Output) {
	if c.Message == "" {
		out.Fail(messagekey.CommandsGenericInvalidMessage)
		return
	}
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	h.Broadcast(&packet.Text{TextType: packet.TextTypeAnnouncement, SourceName: src.Name(),
		Message: "[" + src.Name() + "] " + messageText(src, string(c.Message))})
	out.Succeed()
}

// me is /me <message>.
type me struct {
	Message command.Text
}

// Run tells everyone what the source does.
func (c me) Run(src command.Source, out *command.Output) {
	if c.Message == "" {
		out.Fail(messagekey.CommandsGenericInvalidMessage)
		return
	}
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	h.Broadcast(&packet.Text{TextType: packet.TextTypeChat, Message: "* " + src.Name() + " " + messageText(src, string(c.Message))})
	out.Succeed()
}

// list is /list.
type list struct{}

// Run answers with how many players are online and their names: in the runner's world and then how many on the whole
// server, or for the console world by world. A server with one world answers as BDS.
func (list) Run(src command.Source, out *command.Output) {
	h, ok := hostOf(src, out)
	if !ok {
		return
	}
	online, worlds := h.Online(), h.Server().Worlds()
	_, console := src.(*player.ConsoleSource)
	byWorld := console && len(worlds) > 1
	if byWorld {
		online = h.Server().Online()
	}
	out.Answer(messagekey.CommandsPlayersList, strconv.Itoa(len(online)), strconv.Itoa(h.MaxPlayers()))
	if !byWorld {
		out.Also(messagekey.CommandsPlayersListNames, playerNames(online))
		if len(worlds) > 1 {
			out.Also(fmt.Sprintf("%d on the whole server", len(h.Server().Online())))
		}
		return
	}
	for _, w := range worlds {
		out.Also(w.LevelName() + ": " + playerNames(w.Online()))
	}
}

// playerNames is the names of the players of list, as /list prints them.
func playerNames(list []*player.Player) string {
	names := make([]string, len(list))
	for i, p := range list {
		names[i] = p.Name()
	}
	return strings.Join(names, ", ")
}

// kick is /kick <name> [reason].
type kick struct {
	Name   command.ServerTargetsOrNone
	Reason command.Text
}

// Run disconnects the players, showing them the reason.
func (c kick) Run(src command.Source, out *command.Output) {
	if len(c.Name.List) == 0 {
		out.Fail(command.KeyNoTarget)
		out.Fail(messagekey.CommandsKickNotFound, c.Name.Selector.String())
		return
	}
	list, ok := onlyPlayers(out, c.Name.List)
	if !ok {
		return
	}
	reason := messageText(src, string(c.Reason))
	for _, p := range list {
		out.Success(messagekey.CommandsKickSuccessReason, p.Name(), reason)
	}
	for _, p := range list {
		p.Kick(reason)
	}
}
