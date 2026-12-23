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

// msgCommand is /msg <targets> <message>: a private message to every player the targets name.
type msgCommand struct {
	Player  command.Targets
	Message command.Text
}

// Run sends a private message to each player named.
func (c msgCommand) Run(src command.Source, out *command.Output) {
	p, ok := player.SourcePlayer(src)
	if !ok {
		out.Error(keyConsoleAndChat)
		return
	}
	if c.Message == "" {
		out.Error(messagekey.CommandsGenericInvalidMessage)
		return
	}
	sent := false
	for _, t := range c.Player.List {
		target, ok := t.(*player.Player)
		if !ok {
			continue
		}
		c.whisper(p, target)
		sent = true
	}
	if !sent {
		out.Error(command.KeyNoPlayer)
	}
}

// whisper sends the message from p to target, a copy back to p, and remembers p for /reply.
func (c msgCommand) whisper(p, target *player.Player) {
	target.Send(&packet.Text{TextType: packet.TextTypeWhisper, SourceName: p.Name(), Message: string(c.Message)})
	p.Send(&packet.Text{TextType: packet.TextTypeWhisper, SourceName: target.Name(), Message: string(c.Message)})
	target.SetLastWhisperFrom(p)
}
