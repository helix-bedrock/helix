package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol/packet"
)

// msgSpec is the /tell command spec, which BDS also takes as /msg and /w.
var msgSpec = command.Spec{
	Name: commandname.Tell,
	Overloads: []command.Runnable{
		msgCommand{},
	},
}

// msgCommand is /tell <target> <message>: a private message to every player the target names.
type msgCommand struct {
	Target  command.Targets
	Message command.Text
}

// Run sends a private message to each player named, from a player, the console or a command
// block. Selectors in the message read as the names they find.
func (c msgCommand) Run(src command.Source, out *command.Output) {
	if c.Message == "" {
		out.Fail(messagekey.CommandsGenericInvalidMessage)
		return
	}
	if len(c.Target.List) == 0 {
		out.Error(command.KeyNoPlayer)
		return
	}
	list, ok := onlyPlayers(out, c.Target.List)
	if !ok {
		return
	}
	text := messageText(src, string(c.Message))
	from, isPlayer := player.SourcePlayer(src)
	for _, target := range list {
		target.Send(whisper(src.Name(), text))
		if !isPlayer {
			out.Success(messagekey.CommandsMessageDisplayOutgoing, target.Name(), text)
			continue
		}
		// Helix's own: the sender reads its message in chat, and the target can /reply.
		from.Send(whisper(target.Name(), text))
		target.SetLastWhisperFrom(from)
	}
}

// whisper is a private message as the chat shows it, with the name beside it.
func whisper(name, text string) *packet.Text {
	return &packet.Text{TextType: packet.TextTypeWhisper, SourceName: name, Message: text}
}
