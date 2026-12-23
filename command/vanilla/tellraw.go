package vanilla

import (
	"strings"

	"github.com/helix-bedrock/helix-data/commandenum"
	"github.com/helix-bedrock/helix-data/commandname"
	"github.com/helix-bedrock/helix-data/commandword"
	"github.com/helix-bedrock/helix-data/messagekey"
	"github.com/helix-bedrock/helix/actor/player"
	"github.com/helix-bedrock/helix/command"
	"github.com/helix-bedrock/protocol/packet"
)

// /tellraw and /titleraw, matching BDS 1.26.70: a rawtext message ({"rawtext":[...]})
// whose selector and score parts are worked out on the server when the command runs ("*"
// for each player it goes to, its own), then sent as a text object. tellraw answers
// nothing; titleraw's game director level is assumed from its family (unconfirmed).

var tellrawSpec = command.Spec{
	Name: commandname.Tellraw, Permission: command.GameDirectors,
	Overloads: []command.Runnable{tellraw{}},
}

var titlerawSpec = command.Spec{
	Name: commandname.Titleraw, Permission: command.GameDirectors,
	Overloads: []command.Runnable{titlerawClear{}, titlerawReset{}, titlerawText{}, titlerawTimes{}},
}

// tellraw is /tellraw <target> <raw json message>.
type tellraw struct {
	Target  command.Targets `cmd:"target"`
	Message command.JSON    `cmd:"raw json message"`
}

// Run sends each player the message as it reads for them, and says nothing.
func (c tellraw) Run(src command.Source, out *command.Output) {
	list := players(c.Target.List)
	if len(list) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	msg, err := parseRawText(string(c.Message))
	if err != "" {
		out.Fail(string(err))
		return
	}
	r := rawResolver{src: src, board: boardOf(src)}
	msg = r.fix(msg)
	for _, p := range list {
		p.Send(&packet.Text{TextType: packet.TextTypeObject, Message: r.forReader(msg, p)})
	}
	out.Succeed()
}

// titleKind is where /titleraw puts its text: title, subtitle or actionbar.
type titleKind string

// Type is the list's name.
func (titleKind) Type() string { return commandenum.TitleRawSet }

// titlerawText is /titleraw <player> <title|subtitle|actionbar> <raw json titleText>.
type titlerawText struct {
	Player  command.Targets `cmd:"player"`
	Kind    titleKind       `cmd:"titleLocation"`
	Message command.JSON    `cmd:"raw json titleText"`
}

// Run shows each player the text as it reads for them.
func (c titlerawText) Run(src command.Source, out *command.Output) {
	if len(players(c.Player.List)) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	msg, err := parseRawText(string(c.Message))
	if err != "" {
		out.Fail(string(err))
		return
	}
	action := int32(packet.TitleActionTitleTextObject)
	switch c.Kind {
	case commandword.Subtitle:
		action = packet.TitleActionSubtitleTextObject
	case commandword.Actionbar:
		action = packet.TitleActionActionbarTextObject
	}
	r := rawResolver{src: src, board: boardOf(src)}
	msg = r.fix(msg)
	titleEach(out, titlerawKey, c.Player.List, func(p *player.Player) packet.Packet {
		return &packet.SetTitle{ActionType: action, Text: r.forReader(msg, p)}
	})
}

// titlerawClear is /titleraw <player> clear.
type titlerawClear struct {
	Player command.Targets `cmd:"player"`
	Clear  command.Literal `cmd:"clear"`
}

// Run takes the title off the players' screens.
func (c titlerawClear) Run(_ command.Source, out *command.Output) {
	titleEach(out, titlerawKey, c.Player.List, func(*player.Player) packet.Packet { return &packet.SetTitle{ActionType: packet.TitleActionClear} })
}

// titlerawReset is /titleraw <player> reset.
type titlerawReset struct {
	Player command.Targets `cmd:"player"`
	Reset  command.Literal `cmd:"reset"`
}

// Run clears the players' titles and puts their timings back to the defaults.
func (c titlerawReset) Run(_ command.Source, out *command.Output) {
	titleEach(out, titlerawKey, c.Player.List, func(*player.Player) packet.Packet { return &packet.SetTitle{ActionType: packet.TitleActionReset} })
}

// titlerawTimes is /titleraw <player> times <fadeIn> <stay> <fadeOut>, in ticks.
type titlerawTimes struct {
	Player  command.Targets `cmd:"player"`
	Times   command.Literal `cmd:"times"`
	FadeIn  int32           `cmd:"fadeIn"`
	Stay    int32           `cmd:"stay"`
	FadeOut int32           `cmd:"fadeOut"`
}

// Run sets how long the players' titles fade in, stay and fade out.
func (c titlerawTimes) Run(_ command.Source, out *command.Output) {
	titleEach(out, titlerawKey, c.Player.List, func(*player.Player) packet.Packet {
		return &packet.SetTitle{ActionType: packet.TitleActionSetDurations, FadeInDuration: c.FadeIn, RemainDuration: c.Stay, FadeOutDuration: c.FadeOut}
	})
}

// titlerawKey is what /titleraw answers with.
const titlerawKey = messagekey.CommandsTitlerawSuccess

// titleEach sends each player its packet and says the command worked once with key, naming
// them, as BDS does.
func titleEach(out *command.Output, key string, targets []command.Target, pk func(p *player.Player) packet.Packet) {
	list := players(targets)
	if len(list) == 0 {
		out.Fail(command.KeyNoTarget)
		return
	}
	names := make([]string, len(list))
	for i, p := range list {
		p.Send(pk(p))
		names[i] = p.Name()
	}
	out.Success(key, strings.Join(names, ", "))
}
