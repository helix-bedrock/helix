package vanilla

import (
	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
)

// BDS 1.26.60's /fog (FogCommand: push, pop, remove): fog
// <victim> push <fogId> <userProvidedId>, fog <victim> pop|remove <userProvidedId>. Fog IDs
// are not checked against the resource packs' fog definitions, which BDS does.

var fog = command.Spec{
	Name: commandname.Fog, Permission: command.GameDirectors,
	Overloads: []command.Runnable{fogPush{}, fogTake{}},
}

// fogPush is /fog <victim> push <fogId> <userProvidedId>.
type fogPush struct {
	Victim command.Targets
	Push   command.Literal `cmd:"push"`
	FogID  string          `cmd:"fogId"`
	User   string          `cmd:"userProvidedId"`
}

// fogTaking is how /fog takes fogs away: pop the newest one with the user's ID, or remove all of them.
type fogTaking string

// Type is the list's name.
func (fogTaking) Type() string { return commandenum.Delete }

// fogTake is /fog <victim> <pop|remove> <userProvidedId>.
type fogTake struct {
	Victim command.Targets
	Mode   fogTaking
	User   string `cmd:"userProvidedId"`
}

// eachVictim runs fn on each player target on its own region. The runner is told of success
// at once; a victim that refuses (full stack, no such user ID) is reported to a player runner
// when its region gets to it.
func eachVictim(src command.Source, t command.Targets, out *command.Output, fn func(p *player.Player) bool, done, refused, param string) {
	runner, _ := player.SourcePlayer(src)
	found := false
	for _, v := range t.List {
		p, ok := v.(*player.Player)
		if !ok {
			continue
		}
		found = true
		name := p.Name()
		p.Run(func(p *player.Player) {
			if !fn(p) && runner != nil {
				runner.Run(func(r *player.Player) { r.MessageTranslated(refused, param, name) })
			}
		})
	}
	if !found {
		out.Fail(command.KeyNoTarget)
		return
	}
	out.Success(done, param)
}

// Run pushes the fog on each victim.
func (c fogPush) Run(src command.Source, out *command.Output) {
	user := c.User
	eachVictim(src, c.Victim, out, func(p *player.Player) bool { return p.PushFog(c.FogID, user) },
		messagekey.CommandsFogSuccessPush, messagekey.CommandsFogLimitReached, c.FogID)
}

// Run takes fogs off each victim.
func (c fogTake) Run(src command.Source, out *command.Output) {
	user, take, done := c.User, (*player.Player).RemoveFogs, messagekey.CommandsFogSuccessRemove
	if c.Mode == commandword.Pop {
		take, done = (*player.Player).PopFog, messagekey.CommandsFogSuccessPop
	}
	eachVictim(src, c.Victim, out, func(p *player.Player) bool { return take(p, user) },
		done, messagekey.CommandsFogInvalidUserId, user)
}
